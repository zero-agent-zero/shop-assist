package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
)

const (
	maxWhyRunes = 200
	maxAlts     = 2
)

const pickPrompt = `Step: pick
You choose parts for a desktop PC for a visitor in Iran, from candidate lists priced on Digikala.
Pick exactly one candidate id from each category's list, using only ids from that list. Prefer parts that fit the visitor's use and the category's "want"; stay within the total budget.
The parts must work together: the CPU socket matches the motherboard socket, the memory type matches the motherboard, the case supports the motherboard size, the cooler supports the CPU socket, and the power supply covers the CPU and graphics card power plus 80 W with about 30% headroom.
Give a one-line reason per pick, and up to two alternative ids per category from the same list.
Reply with one JSON object only, no prose:
{"picks": {"<category>": "<id>"}, "why": {"<category>": "one line"}, "alternatives": {"<category>": ["<id>", "<id>"]}}
`

func pickSystem(needs Needs, locale string) string {
	system := pickPrompt + preferenceLines(needs)
	if !needs.NeedsGraphics {
		system += "There is no graphics card: the CPU must have \"integratedGraphics\": true.\n"
	}
	if locale == "fa" {
		system += "Write the reasons in Persian.\n"
	} else {
		system += "Write the reasons in English.\n"
	}
	return system
}

// pickPayload lists the needs and candidates for the AI, bounded in size.
func pickPayload(needs Needs, cands map[builder.Category][]candidate) string {
	type item struct {
		ID          string         `json:"id"`
		Title       string         `json:"title"`
		PriceTomans int64          `json:"priceTomans"`
		Specs       *builder.Specs `json:"specs,omitempty"`
	}
	type category struct {
		Want         string `json:"want,omitempty"`
		TargetTomans int64  `json:"targetTomans"`
		Candidates   []item `json:"candidates"`
	}
	out := struct {
		BudgetTomans  int64                         `json:"budgetTomans"`
		Summary       string                        `json:"summary,omitempty"`
		NeedsGraphics bool                          `json:"needsGraphics"`
		Tier          string                        `json:"tier"`
		Priorities    []string                      `json:"priorities,omitempty"`
		Categories    map[builder.Category]category `json:"categories"`
	}{needs.BudgetTomans, needs.Summary, needs.NeedsGraphics, needs.Tier, needs.Priorities, map[builder.Category]category{}}
	for c, list := range cands {
		entry := category{Want: needs.Parts[c].Want, TargetTomans: targetTomans(needs, c)}
		for _, cand := range list {
			it := item{ID: cand.id, Title: truncateRunes(cand.title(), maxTitleRunes), PriceTomans: cand.price()}
			if cand.part != nil {
				specs := builder.KnownSpecs(c, cand.part.Specs)
				it.Specs = &specs
			}
			entry.Candidates = append(entry.Candidates, it)
		}
		out.Categories[c] = entry
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

// attempt is one pick and what Go found when checking it.
type attempt struct {
	reply      string // the AI's reply, kept for the retry conversation
	invalid    string // why the pick could not be used; "" when complete
	picks      map[builder.Category]candidate
	why        map[builder.Category]string
	alts       map[builder.Category][]string
	selections []builder.Selection
	review     builder.Review
	failures   []string
	warning    bool
}

// better reports whether complete attempt a beats complete attempt b: fewer
// failures, then (among passing attempts) no warnings, then a lower total.
func (a *attempt) better(b *attempt) bool {
	if len(a.failures) != len(b.failures) {
		return len(a.failures) < len(b.failures)
	}
	if len(a.failures) == 0 && a.warning != b.warning {
		return !a.warning
	}
	return a.review.TotalTomans < b.review.TotalTomans
}

// specRead is a remembered spec read; known is false when the AI call cap
// stopped it.
type specRead struct {
	result specread.Result
	known  bool
}

type readKey struct {
	id       int64
	category builder.Category
}

// run carries one Suggest call's state.
type run struct {
	s      *Suggester
	needs  Needs
	cands  map[builder.Category][]candidate
	calls  *aiBudget
	reads  map[readKey]specRead
	now    time.Time
	locale string
}

func neededCategories(needs Needs) []builder.Category {
	return slices.DeleteFunc(slices.Clone(builder.Categories), func(c builder.Category) bool {
		_, ok := needs.Parts[c]
		return !ok
	})
}

// evaluate parses a pick reply and checks it. The error is only for a
// rate-limited spec read; an unusable pick sets attempt.invalid.
func (r *run) evaluate(ctx context.Context, reply string) (*attempt, error) {
	a := &attempt{reply: reply, picks: map[builder.Category]candidate{}, why: map[builder.Category]string{},
		alts: map[builder.Category][]string{}}
	obj, ok := specread.FirstObject(reply)
	var picks map[builder.Category]string
	if !ok || json.Unmarshal(obj["picks"], &picks) != nil {
		a.invalid = "the reply was not the JSON object asked for"
		return a, nil
	}
	var why map[builder.Category]string
	_ = json.Unmarshal(obj["why"], &why) // optional
	var alts map[builder.Category][]string
	_ = json.Unmarshal(obj["alternatives"], &alts) // optional
	var problems []string
	for _, c := range neededCategories(r.needs) {
		cand, ok := findCandidate(r.cands[c], picks[c])
		if !ok {
			problems = append(problems, fmt.Sprintf("%s: pick one id from the %s list", c, c))
			continue
		}
		a.picks[c] = cand
		if text := strings.TrimSpace(why[c]); text != "" {
			a.why[c] = truncateRunes(text, maxWhyRunes)
		}
		a.alts[c] = alts[c]
	}
	if len(problems) > 0 {
		a.invalid = strings.Join(problems, "; ")
		return a, nil
	}
	for _, c := range neededCategories(r.needs) {
		sel, problem, err := r.pickedSelection(ctx, a.picks[c])
		if err != nil {
			return nil, err
		}
		if problem != "" {
			problems = append(problems, problem)
			continue
		}
		a.selections = append(a.selections, sel)
	}
	if len(problems) > 0 {
		a.invalid = strings.Join(problems, "; ")
		return a, nil
	}
	a.review = builder.ReviewSelections(a.selections)
	for _, check := range a.review.Checks {
		switch check.Status {
		case builder.StatusMismatch:
			a.failures = append(a.failures, check.Rule)
		case builder.StatusWarning:
			a.warning = true
		}
	}
	if a.review.TotalTomans > r.needs.BudgetTomans {
		a.failures = append(a.failures, "budget")
	}
	if !r.needs.NeedsGraphics && !integratedGraphics(a.picks[builder.CPU]) {
		a.failures = append(a.failures, "display_output")
	}
	return a, nil
}

// integratedGraphics is true only for a catalog CPU flagged with built-in
// graphics; unknown counts as no.
func integratedGraphics(c candidate) bool {
	if c.part == nil {
		return false
	}
	g := c.part.Specs.IntegratedGraphics
	return g != nil && *g
}

// pickedSelection builds the selection for a pick, reading a Digikala
// product's specs. A non-empty problem makes the attempt invalid: the
// product is not of its category, or the AI call cap left its specs unread.
func (r *run) pickedSelection(ctx context.Context, c candidate) (builder.Selection, string, error) {
	if c.part != nil {
		return r.selection(c, c.part.Specs, nil), "", nil
	}
	read, err := r.read(ctx, c)
	switch {
	case err != nil:
		return builder.Selection{}, "", err
	case !read.known:
		return builder.Selection{}, fmt.Sprintf("%s: the specs of %s could not be read", c.category, c.id), nil
	case !read.result.MatchesCategory:
		return builder.Selection{}, fmt.Sprintf("%s: %s is not a %s", c.category, c.id, c.category), nil
	}
	return r.selection(c, read.result.Specs, read.result.AIFields), "", nil
}

// read reads a Digikala candidate's specs once per Suggest. The caller's
// allow saying no gives ErrRateLimited; the AI call cap leaves the read
// unknown; any other failure (spec table, AI, context) gives ErrUnavailable.
func (r *run) read(ctx context.Context, c candidate) (specRead, error) {
	key := readKey{c.product.ID, c.category}
	if read, ok := r.reads[key]; ok {
		return read, nil
	}
	load := func(ctx context.Context) (pricing.ProductSpecs, error) {
		if r.s.o.Tables == nil {
			return pricing.ProductSpecs{}, errors.New("no spec source")
		}
		return r.s.o.Tables.Specs(ctx, c.product.ID)
	}
	res, err := r.s.o.Reader.Read(ctx, c.product.ID, c.category, load, r.calls.take)
	switch {
	case r.calls.denied:
		return specRead{}, ErrRateLimited
	case err == nil:
		read := specRead{result: res, known: true}
		r.reads[key] = read
		return read, nil
	case errors.Is(err, specread.ErrRateLimited) && ctx.Err() == nil:
		read := specRead{} // the call cap was reached
		r.reads[key] = read
		return read, nil
	}
	return specRead{}, unavailable("spec read", err)
}

// selection builds a builder selection with a signed Digikala quote, like one
// chosen in the builder's Digikala picker.
func (r *run) selection(c candidate, specs builder.Specs, aiFields []string) builder.Selection {
	quote := pricing.Refresh(nil, c.product, r.now)
	sel := builder.Selection{Category: c.category}
	if c.part != nil {
		sel.CatalogID = c.part.ID
		sel.Specs = c.part.Specs
	} else {
		sel.CustomName = strings.TrimSpace(truncateRunes(c.title(), 160))
		sel.Specs = builder.KnownSpecs(c.category, specs)
		sel.AIFields = builder.KeepAIFields(sel.Specs, aiFields)
	}
	sel.PriceTomans = quote.PriceTomans
	fetched := quote.FetchedAt
	sel.PriceUpdatedAt = &fetched
	sel.PriceSource = builder.PriceDigikala
	sel.Digikala = &quote
	sel.DigikalaToken = r.s.o.Signer.Sign(quote)
	return sel
}

// feedback tells the AI why its first pick failed.
func (r *run) feedback(a *attempt) string {
	var b strings.Builder
	if a.invalid != "" {
		fmt.Fprintf(&b, "Your picks could not be used: %s.\n", a.invalid)
	} else {
		b.WriteString("Your picks failed these checks:\n")
		for _, f := range a.failures {
			switch f {
			case "budget":
				fmt.Fprintf(&b, "- budget: total %d tomans, budget %d tomans, over by %d tomans\n",
					a.review.TotalTomans, r.needs.BudgetTomans, a.review.TotalTomans-r.needs.BudgetTomans)
			case "display_output":
				b.WriteString("- display_output: there is no graphics card, so the CPU must have \"integratedGraphics\": true\n")
			default:
				for _, check := range a.review.Checks {
					if check.Rule == f {
						fmt.Fprintf(&b, "- %s: %q does not fit %q\n", f, check.Actual, check.Expected)
					}
				}
			}
		}
		fmt.Fprintf(&b, "Total %d tomans, budget %d tomans.\n", a.review.TotalTomans, r.needs.BudgetTomans)
	}
	b.WriteString("Pick again from the same lists and reply with the same JSON shape only.")
	return b.String()
}

// pickMessages is the first pick conversation, or the retry after first.
func (r *run) pickMessages(first *attempt) []llm.Message {
	msgs := []llm.Message{
		{Role: "system", Content: pickSystem(r.needs, r.locale)},
		{Role: "user", Content: pickPayload(r.needs, r.cands)},
	}
	if first != nil {
		msgs = append(msgs,
			llm.Message{Role: "assistant", Content: first.reply},
			llm.Message{Role: "user", Content: r.feedback(first)})
	}
	return msgs
}

// alternatives keeps the AI's alternatives whose specs are known and that
// add no mismatch (nor a display-output failure) when swapped in.
func (r *run) alternatives(a *attempt) map[builder.Category][]Alternative {
	out := map[builder.Category][]Alternative{}
	for i, picked := range a.selections {
		c := picked.Category
		var kept []Alternative
		var seen []string
		for _, id := range a.alts[c] {
			if len(kept) == maxAlts {
				break
			}
			cand, ok := findCandidate(r.cands[c], id)
			if !ok || id == a.picks[c].id || slices.Contains(seen, id) {
				continue
			}
			seen = append(seen, id)
			sel, ok := r.knownSelection(cand)
			if !ok || (c == builder.CPU && !r.needs.NeedsGraphics && !integratedGraphics(cand)) {
				continue
			}
			swapped := slices.Clone(a.selections)
			swapped[i] = sel
			if slices.ContainsFunc(builder.CheckCompatibility(swapped), func(check builder.Check) bool {
				return check.Status == builder.StatusMismatch && builder.RuleInvolves(check.Rule, c)
			}) {
				continue
			}
			kept = append(kept, Alternative{Selection: sel, DeltaTomans: cand.price() - a.picks[c].price()})
		}
		if len(kept) > 0 {
			out[c] = kept
		}
	}
	return out
}

// knownSelection builds an alternative's selection without new AI calls.
func (r *run) knownSelection(c candidate) (builder.Selection, bool) {
	if c.part != nil {
		return r.selection(c, c.part.Specs, nil), true
	}
	if len(builder.CategoryFields(c.category)) == 0 {
		return r.selection(c, builder.Specs{}, nil), true
	}
	read, ok := r.reads[readKey{c.product.ID, c.category}]
	if !ok || !read.known || !read.result.MatchesCategory {
		return builder.Selection{}, false
	}
	// Known means every compatibility field of the category was read.
	present := builder.PresentFields(builder.KnownSpecs(c.category, read.result.Specs))
	for _, field := range builder.CategoryFields(c.category) {
		if !slices.Contains(present, field) {
			return builder.Selection{}, false
		}
	}
	return r.selection(c, read.result.Specs, read.result.AIFields), true
}
