package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
	"shop-assist/internal/specverify"
)

const (
	maxWhyRunes = 200
	maxAlts     = 2
)

const pickPrompt = `Step: pick
You choose parts for a desktop PC for a visitor in Iran, from candidate lists priced by Iranian online shops.
Pick exactly one candidate id from each category's list, using only ids from that list. Prefer parts that fit the visitor's use, the category's "want" and the visitorNote if there is one; stay within the total budget.
The parts must work together: the CPU socket matches the motherboard socket, the memory type matches the motherboard, the case supports the motherboard size, the cooler supports the CPU socket, and the power supply covers the CPU and graphics card power plus 80 W with about 30% headroom.
Spend the budget where the use needs it: for gaming the graphics card first, then the CPU; for creative work the CPU, memory and graphics card; for office work the CPU and the drive. A category's "targetTomans" is a guide, not a limit: save on the case, cooler, board and drive when that buys a clearly faster main part, but keep a power supply of a known maker. Judge parts by their real performance, not their price: an older or weaker chip can cost more than a better one. Do not leave much of the budget unused while a clearly faster main part still fits it, unless the tier is economy.
Give a short reason per pick (at most 10 words), and up to two alternative ids per category from the same list.
Reply with one JSON object only, no prose:
{"picks": {"<category>": "<id>"}, "why": {"<category>": "short reason"}, "alternatives": {"<category>": ["<id>", "<id>"]}}
`

func pickSystem(needs Needs, locale string) string {
	system := pickPrompt + preferenceLines(needs)
	if !needs.NeedsGraphics {
		system += "There is no graphics card: the CPU must have \"integratedGraphics\": true.\n"
	}
	if needs.Storage == StorageSplit {
		system += "\"storage#1\" is a second drive: a hard disk for data.\n"
	}
	if needs.MemorySticks > 1 {
		system += "A candidate with a count is bought that many times; its priceTomans covers them all.\n"
	}
	if locale == "fa" {
		system += "Write the reasons in Persian.\n"
	} else {
		system += "Write the reasons in English.\n"
	}
	return system
}

// pickPayload lists the needs and candidates for the AI, bounded in size.
func pickPayload(needs Needs, cands map[builder.Category][]candidate, info ...func(candidate) pickSpec) string {
	type item struct {
		ID          string         `json:"id"`
		Title       string         `json:"title"`
		PriceTomans int64          `json:"priceTomans"`
		Count       int            `json:"count,omitempty"`
		Specs       *builder.Specs `json:"specs,omitempty"`
		Pairing     string         `json:"pairingWarning,omitempty"`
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
		VisitorNote   string                        `json:"visitorNote,omitempty"`
		Categories    map[builder.Category]category `json:"categories"`
	}{needs.BudgetTomans, needs.Summary, needs.NeedsGraphics, needs.Tier, needs.Priorities, needs.Note, map[builder.Category]category{}}
	for c, list := range cands {
		entry := category{Want: needs.Parts[c].Want, TargetTomans: targetTomans(needs, c)}
		for _, cand := range list {
			it := item{ID: cand.id, Title: truncateRunes(cand.title(), maxTitleRunes), PriceTomans: cand.line()}
			if len(info) > 0 {
				spec := info[0](cand)
				it.Specs, it.Pairing = spec.specs, spec.warning
			}
			if cand.count() > 1 {
				it.Count = cand.count()
			}
			entry.Candidates = append(entry.Candidates, it)
		}
		out.Categories[c] = entry
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

// attempt is one set of picks and what Go found when checking it.
type attempt struct {
	picks      map[builder.Category]candidate
	why        map[builder.Category]string
	alts       map[builder.Category][]string
	selections []builder.Selection // in neededCategories (slot) order
	review     builder.Review
	failures   []string
	warning    bool
}

// specRead is a remembered spec read; known is false when the AI call cap
// stopped it.
type specRead struct {
	result      specread.Result
	known       bool
	provisional bool
}

type readKey struct {
	ref      shop.Ref
	category builder.Category
}

// run carries one Suggest call's state. reads is shared by concurrent reads.
type run struct {
	s     *Suggester
	needs Needs
	cands map[builder.Category][]candidate
	// found is every candidate the searches gave, before the shortlist
	// around each slot's price target; the budget check looks at all of them.
	found        map[builder.Category][]candidate
	candMu       sync.Mutex // guards cands while an agent turn's tools run
	calls        *aiBudget
	mu           sync.Mutex
	reads        map[readKey]specRead
	repairReads  int // reads of parts the AI did not pick, at most maxRepairReads
	now          time.Time
	locale       string
	pairWarnings map[readKey]string
	webReads     map[readKey]bool
	crossed      map[string]bool // candidate ids looked up in every shop
	// problem is the AI's own reason, in the visitor's language, when its
	// answer held no usable build (a short budget, say).
	problem string
}

// neededCategories lists the slots the needs ask for, in slotOrder.
func neededCategories(needs Needs) []builder.Category {
	return slices.DeleteFunc(slices.Clone(slotOrder), func(c builder.Category) bool {
		_, ok := needs.Parts[c]
		return !ok
	})
}

// pickMessages is the single pick conversation.
func (r *run) pickMessages() []llm.Message {
	return []llm.Message{
		{Role: "system", Content: pickSystem(r.needs, r.locale)},
		{Role: "user", Content: pickPayload(r.needs, r.cands, r.pickSpec)},
	}
}

// evaluate parses the pick reply, reads the picked parts' specs in parallel
// and checks the build. A category whose pick is unknown, or reads as not of
// its category, gets the cheapest candidate that does. A reply without one
// usable pick is unavailable.
func (r *run) evaluate(ctx context.Context, reply string) (*attempt, error) {
	a := &attempt{picks: map[builder.Category]candidate{}, why: map[builder.Category]string{},
		alts: map[builder.Category][]string{}}
	obj, ok := specread.FirstObject(reply)
	var picks map[builder.Category]string
	if !ok || json.Unmarshal(obj["picks"], &picks) != nil {
		return nil, fmt.Errorf("%w: the pick reply was not the JSON asked for", ErrUnavailable)
	}
	var why map[builder.Category]string
	_ = json.Unmarshal(obj["why"], &why) // optional
	var alts map[builder.Category][]string
	_ = json.Unmarshal(obj["alternatives"], &alts) // optional
	var picked []candidate
	for _, c := range neededCategories(r.needs) {
		cand, ok := findCandidate(r.cands[c], picks[c])
		if !ok {
			continue
		}
		a.picks[c] = cand
		picked = append(picked, cand)
		if text := strings.TrimSpace(why[c]); text != "" {
			a.why[c] = truncateRunes(text, maxWhyRunes)
		}
		a.alts[c] = alts[c]
	}
	if len(picked) == 0 {
		return nil, fmt.Errorf("%w: no usable pick", ErrUnavailable)
	}
	if err := r.readAll(ctx, picked); err != nil {
		return nil, err
	}
	for _, c := range neededCategories(r.needs) {
		if cand, ok := a.picks[c]; ok && r.usable(cand) {
			continue
		}
		delete(a.why, c)
		cand, ok, err := r.fill(ctx, c, a.picks[c])
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("%w: no usable %s", ErrUnavailable, c)
		}
		a.picks[c] = cand
	}
	return r.check(a), nil
}

// readAll reads candidates' specs concurrently.
func (r *run) readAll(ctx context.Context, cands []candidate) error {
	errs := make([]error, len(cands))
	var wg sync.WaitGroup
	for i, c := range cands {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.read(ctx, c)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// usable reports whether a candidate was read as being of its category.
func (r *run) usable(c candidate) bool {
	read, ok := r.known(c)
	return ok && read.known && read.result.MatchesCategory
}

// fill returns the cheapest other candidate of a category that reads as of
// that category, within the repair read cap.
func (r *run) fill(ctx context.Context, category builder.Category, not candidate) (candidate, bool, error) {
	for _, cand := range r.cands[category] {
		if cand.id == not.id {
			continue
		}
		ok, err := r.tryRead(ctx, cand)
		if err != nil {
			return candidate{}, false, err
		}
		if ok && r.usable(cand) {
			return cand, true, nil
		}
	}
	return candidate{}, false, nil
}

// tryRead makes sure a candidate the AI did not pick is read, counting
// against maxRepairReads; false when the cap leaves it unread.
func (r *run) tryRead(ctx context.Context, c candidate) (bool, error) {
	if read, ok := r.known(c); ok && !read.provisional {
		return true, nil
	}
	if r.repairReads >= maxRepairReads {
		return false, nil
	}
	r.repairReads++
	_, err := r.read(ctx, c)
	return err == nil, err
}

// check builds the selections of an attempt's picks, all read, and records
// its failures.
func (r *run) check(a *attempt) *attempt {
	a.selections, a.failures, a.warning = nil, nil, false
	for _, c := range neededCategories(r.needs) {
		cand := a.picks[c]
		read, _ := r.known(cand)
		a.selections = append(a.selections, r.selection(cand, read.result))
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
	if !r.needs.NeedsGraphics && !cpuHasIntegratedGraphics(a.selections) {
		a.failures = append(a.failures, "display_output")
	}
	return a
}

// hasIntegratedGraphics is true only for specs read as having built-in
// graphics; unknown counts as no.
func hasIntegratedGraphics(s builder.Specs) bool {
	return s.IntegratedGraphics != nil && *s.IntegratedGraphics
}

func cpuHasIntegratedGraphics(sels []builder.Selection) bool {
	i := slices.IndexFunc(sels, func(s builder.Selection) bool { return s.Category == builder.CPU })
	return i >= 0 && hasIntegratedGraphics(sels[i].Specs)
}

// needsRead reports whether a category's parts are read by the AI in a
// build. Categories with only optional fields (storage: drive type and
// capacity) are not: the reads would cost AI calls no check relies on.
func needsRead(category builder.Category) bool {
	return len(specverify.RequiredFields(category)) > 0
}

// known returns a remembered read.
func (r *run) known(c candidate) (specRead, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	read, ok := r.reads[readKey{c.product.Ref, c.category}]
	if !ok && !r.requiresRead(c) {
		return specRead{result: specread.Result{MatchesCategory: true}, known: true}, true
	}
	return read, ok
}

func (r *run) requiresRead(c candidate) bool {
	return needsRead(c.category) || (c.category == builder.Storage && r.s != nil && (r.s.o.Parts != nil || r.s.o.Agent != nil))
}

func (r *run) remember(c candidate, read specRead) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads[readKey{c.product.Ref, c.category}] = read
}

// read reads a shop candidate's specs once per Suggest, within
// readTimeout. The caller's allow saying no gives ErrRateLimited; the AI call
// cap or a read passing readTimeout leaves the read unknown, so evaluate fills
// the category with another candidate; the request itself running out gives
// ErrAISlow; any other failure (spec table, AI) gives ErrUnavailable.
func (r *run) read(ctx context.Context, c candidate) (specRead, error) {

	if read, ok := r.known(c); ok && !read.provisional {
		return read, nil
	}
	load := func(ctx context.Context) (shop.ProductSpecs, error) {
		if r.s.o.Shops == nil {
			return shop.ProductSpecs{}, errors.New("no spec source")
		}
		return r.s.o.Shops.Specs(ctx, c.product.Ref)
	}
	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	res, err := r.s.o.Reader.Read(readCtx, c.product.Ref, c.category, load, r.calls.take)
	switch {
	case r.calls.wasDenied():
		return specRead{}, ErrRateLimited
	case err == nil:
		read := specRead{result: res, known: true}
		r.remember(c, read)
		return read, nil
	case errors.Is(err, specread.ErrRateLimited) && readCtx.Err() == nil:
		read := specRead{} // the call cap was reached
		r.remember(c, read)
		return read, nil
	case ctx.Err() != nil:
		return specRead{}, fmt.Errorf("%w: spec read: %v", ErrAISlow, err)
	case errors.Is(readCtx.Err(), context.DeadlineExceeded):
		read := specRead{} // this read stalled; another candidate can stand in
		r.remember(c, read)
		return read, nil
	}
	return specRead{}, unavailable("spec read", err)
}

// selection builds a builder selection with a signed shop offer, like one
// chosen in the builder's part picker.
// Specs the read left out are taken from the title (a memory pack's sticks, a
// drive's type and capacity), and memory gets the count of packs the chosen
// layout takes.
func (r *run) selection(c candidate, read specread.Result) builder.Selection {
	quote := pricing.Refresh(nil, c.product, r.now)
	sel := builder.Selection{Category: c.category}
	sel.CustomName = strings.TrimSpace(truncateRunes(c.title(), 160))
	specs := withTitleSpecs(read.Specs, c.specs)
	sel.Specs = builder.KnownSpecs(c.category, specs)
	if c.category == builder.Memory {
		if n := r.units(c, sel.Specs); n > 1 {
			sel.Quantity = n
		}
	}
	sel.AIFields = builder.KeepAIFields(sel.Specs, read.AIFields)
	sel.FieldSources, sel.SourceURL = read.FieldSources, read.SourceURL
	sel.PriceTomans = quote.PriceTomans
	fetched := quote.FetchedAt
	sel.PriceUpdatedAt = &fetched
	sel.Offer = &quote
	sel.OfferToken = r.s.o.Signer.Sign(quote)
	return sel
}

// withTitleSpecs fills the memory and drive fields a read left empty from
// the title's.
func withTitleSpecs(specs, title builder.Specs) builder.Specs {
	if specs.StickGB == 0 && specs.Sticks == 0 {
		specs.StickGB, specs.Sticks = title.StickGB, title.Sticks
	}
	if specs.DriveType == "" {
		specs.DriveType = title.DriveType
	}
	if specs.CapacityGB == 0 {
		specs.CapacityGB = title.CapacityGB
	}
	if specs.Memory == "" {
		specs.Memory = title.Memory
	}
	if specs.Socket == "" {
		specs.Socket = title.Socket
	}
	if specs.IntegratedGraphics == nil {
		specs.IntegratedGraphics = title.IntegratedGraphics
	}
	return specs
}

// units is how many memory packs the chosen layout takes: from the read
// sticks per pack when they fit the layout, else from the title.
func (r *run) units(c candidate, specs builder.Specs) int {
	want := r.needs.MemorySticks
	if r.needs.MemoryGB == 0 || want == 0 {
		return c.count()
	}
	if specs.Sticks > 0 && specs.StickGB == r.needs.MemoryGB/want && want%specs.Sticks == 0 &&
		want/specs.Sticks <= builder.MaxMemoryCount {
		return want / specs.Sticks
	}
	return c.count()
}

// alternatives keeps the AI's alternatives whose specs are known and that
// add no mismatch (nor a display-output failure) when swapped in.
func (r *run) alternatives(a *attempt) map[builder.Category][]Alternative {
	out := map[builder.Category][]Alternative{}
	slots := neededCategories(r.needs)
	for i := range a.selections {
		c := slots[i]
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
			if !ok || (c == builder.CPU && !r.needs.NeedsGraphics && !hasIntegratedGraphics(sel.Specs)) {
				continue
			}
			swapped := slices.Clone(a.selections)
			swapped[i] = sel
			if slices.ContainsFunc(builder.CheckCompatibility(swapped), func(check builder.Check) bool {
				return check.Status == builder.StatusMismatch && builder.RuleInvolves(check.Rule, categoryOf(c))
			}) {
				continue
			}
			kept = append(kept, Alternative{Selection: sel, DeltaTomans: lineOf(sel) - lineOf(a.selections[i])})
		}
		if len(kept) > 0 {
			out[c] = kept
		}
	}
	return out
}

// otherOffers lists, for every pick and alternative sold by more than one
// shop, each other shop's cheapest offer, cheapest first.
func (r *run) otherOffers(res Result) map[string][]builder.Offer {
	out := map[string][]builder.Offer{}
	add := func(slot builder.Category, sel builder.Selection) {
		if sel.Offer == nil {
			return
		}
		ref := shop.Ref{Shop: sel.Offer.Shop, ID: sel.Offer.ListingID}
		i := slices.IndexFunc(r.cands[slot], func(c candidate) bool { return c.product.Ref == ref })
		if i < 0 {
			return
		}
		if others := otherShops(r.cands[slot][i], r.now); len(others) > 0 {
			out[ref.String()] = others
		}
	}
	for i, sel := range res.Selections {
		add(res.Slots[i], sel)
	}
	for slot, alts := range res.Alternatives {
		for _, alt := range alts {
			add(slot, alt.Selection)
		}
	}
	return out
}

// otherShops is the cheapest offer of each shop other than the picked one's.
func otherShops(c candidate, now time.Time) []builder.Offer {
	seen := map[string]bool{c.product.Ref.Shop: true}
	var out []builder.Offer
	for _, listing := range c.offers { // cheapest first
		if seen[listing.Ref.Shop] {
			continue
		}
		seen[listing.Ref.Shop] = true
		out = append(out, pricing.Refresh(nil, listing, now))
	}
	return out
}

// knownSelection builds an alternative's selection without new AI calls.
func (r *run) knownSelection(c candidate) (builder.Selection, bool) {
	read, ok := r.known(c)
	// A category the AI does not read (storage) is offered as is when its
	// specs are not read at all, or when its title gives the capacity.
	if !needsRead(c.category) && (!r.requiresRead(c) || withTitleSpecs(read.result.Specs, c.specs).CapacityGB > 0) {
		return r.selection(c, read.result), true
	}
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
	return r.selection(c, read.result), true
}

// lineOf is a selection's line price, 0 when unpriced.
func lineOf(sel builder.Selection) int64 {
	if line := sel.LineTomans(); line != nil {
		return *line
	}
	return 0
}
