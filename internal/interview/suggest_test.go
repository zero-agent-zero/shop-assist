package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
	"shop-assist/internal/specverify"
)

// --- fakes ---

// scriptedChat answers by the system prompt's first line ("Step: match",
// "Step: pick"); each step replays its replies in order, repeating the last.
type scriptedChat struct {
	mu      sync.Mutex
	replies map[string][]string
	errs    map[string]error
	calls   map[string][][]llm.Message
}

func (c *scriptedChat) Chat(_ context.Context, msgs []llm.Message) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	step, _, _ := strings.Cut(msgs[0].Content, "\n")
	if c.calls == nil {
		c.calls = map[string][][]llm.Message{}
	}
	c.calls[step] = append(c.calls[step], msgs)
	if err := c.errs[step]; err != nil {
		return "", err
	}
	list := c.replies[step]
	if len(list) == 0 {
		return "", fmt.Errorf("no reply scripted for %q", step)
	}
	n := len(c.calls[step]) - 1
	if n >= len(list) {
		n = len(list) - 1
	}
	return list[n], nil
}

func (c *scriptedChat) count(step string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.calls[step])
}

type fakePrices struct {
	mu         sync.Mutex
	products   map[int64]shop.Listing
	searches   map[string][]shop.Listing
	searchErr  error
	productErr error
	queries    []string
}

func dkRef(id int64) shop.Ref { return shop.Ref{Shop: "digikala", ID: strconv.FormatInt(id, 10)} }

// refID is the numeric id of a fixture listing.
func refID(ref shop.Ref) int64 {
	id, _ := strconv.ParseInt(ref.ID, 10, 64)
	return id
}

func (f *fakePrices) Search(_ context.Context, q string) ([]shop.Listing, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, q)
	if f.searchErr != nil {
		return nil, []string{"digikala"}
	}
	if found, ok := f.searches[q]; ok {
		return found, nil
	}
	best := ""
	for k := range f.searches {
		if strings.HasPrefix(q, k) && len(k) > len(best) {
			best = k
		}
	}
	return f.searches[best], nil
}

func (f *fakePrices) Specs(_ context.Context, ref shop.Ref) (shop.ProductSpecs, error) {
	return shop.ProductSpecs{Title: f.products[refID(ref)].Title}, nil
}

// fakeReader mimics specread.Reader: categories without fields need no AI
// call; others ask allow once.
type fakeReader struct {
	mu      sync.Mutex
	results map[int64]specread.Result
	errs    map[int64]error
	reads   []int64
	delay   time.Duration
	stall   map[int64]bool // reads that never answer
}

func (f *fakeReader) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reads)
}

func (f *fakeReader) Read(ctx context.Context, ref shop.Ref, cat builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool) (specread.Result, error) {
	id := refID(ref)
	if len(builder.CategoryFields(cat)) == 0 {
		return specread.Result{MatchesCategory: true}, nil
	}
	if _, err := load(ctx); err != nil {
		return specread.Result{}, specread.ErrSourceUnavailable
	}
	if !allow() {
		return specread.Result{}, specread.ErrRateLimited
	}
	if f.stall[id] {
		<-ctx.Done()
		return specread.Result{}, ctx.Err()
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return specread.Result{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads = append(f.reads, id)
	if err := f.errs[id]; err != nil {
		return specread.Result{}, err
	}
	res, ok := f.results[id]
	if !ok {
		return specread.Result{MatchesCategory: true}, nil
	}
	return res, nil
}

type fakeLearner struct{ got []specverify.Candidate }

func (r *rig) allowCount() int { return int(r.allowed.Load()) }

func (f *fakeLearner) Learn(c specverify.Candidate) { f.got = append(f.got, c) }

// --- fixtures ---

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

type fixturePart struct {
	part  catalog.Part
	price int64
}

func fp(id string, cat builder.Category, specs builder.Specs, price int64) fixturePart {
	return fixturePart{catalog.Part{ID: id, Category: cat, Manufacturer: "Maker", Model: id, Specs: specs}, price}
}

func baseParts() []fixturePart {
	return []fixturePart{
		fp("cpu-7600", builder.CPU, builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: yes()}, 10_000_000),
		fp("cpu-7500f", builder.CPU, builder.Specs{Socket: "AM5", PowerWatts: 65, IntegratedGraphics: no()}, 8_000_000),
		fp("cpu-5600", builder.CPU, builder.Specs{Socket: "AM4", PowerWatts: 76, IntegratedGraphics: no()}, 6_000_000),
		fp("mb-b650", builder.Motherboard, builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "ATX"}, 7_000_000),
		fp("mb-a620", builder.Motherboard, builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "MATX"}, 5_000_000),
		fp("mem-a", builder.Memory, builder.Specs{Memory: "DDR5"}, 3_000_000),
		fp("mem-b", builder.Memory, builder.Specs{Memory: "DDR5"}, 3_500_000),
		fp("ssd-a", builder.Storage, builder.Specs{}, 3_000_000),
		fp("ssd-b", builder.Storage, builder.Specs{}, 2_500_000),
		fp("gpu-4060", builder.Graphics, builder.Specs{PowerWatts: 115}, 15_000_000),
		fp("gpu-7600", builder.Graphics, builder.Specs{PowerWatts: 165}, 14_000_000),
		fp("psu-650", builder.Power, builder.Specs{Wattage: 650}, 4_000_000),
		fp("psu-550", builder.Power, builder.Specs{Wattage: 550}, 3_000_000),
		fp("case-a", builder.Case, builder.Specs{FormFactors: []string{"ATX", "MATX"}}, 2_000_000),
		fp("case-b", builder.Case, builder.Specs{FormFactors: []string{"ATX", "MATX"}}, 2_500_000),
		fp("cool-a", builder.Cooler, builder.Specs{Sockets: []string{"AM5", "AM4"}}, 1_500_000),
		fp("cool-b", builder.Cooler, builder.Specs{Sockets: []string{"AM5", "AM4"}}, 1_000_000),
	}
}

var (
	dkMu  sync.Mutex
	dkIDs = map[string]int64{}
)

// dkID is the Digikala product id a fixture part gets in every rig.
func dkID(partID string) int64 {
	dkMu.Lock()
	defer dkMu.Unlock()
	id, ok := dkIDs[partID]
	if !ok {
		id = int64(100 + len(dkIDs))
		dkIDs[partID] = id
	}
	return id
}

// dk is a fixture part's candidate id.
func dk(partID string) string { return "p:" + dkRef(dkID(partID)).String() }

var goodPicks = map[builder.Category]string{
	builder.CPU: dk("cpu-7600"), builder.Motherboard: dk("mb-b650"), builder.Memory: dk("mem-a"),
	builder.Storage: dk("ssd-a"), builder.Graphics: dk("gpu-4060"), builder.Power: dk("psu-650"),
	builder.Case: dk("case-a"), builder.Cooler: dk("cool-a"),
}

func with(picks map[builder.Category]string, changes ...string) map[builder.Category]string {
	out := map[builder.Category]string{}
	for k, v := range picks {
		out[k] = v
	}
	for i := 0; i+1 < len(changes); i += 2 {
		if changes[i+1] == "" {
			delete(out, builder.Category(changes[i]))
		} else {
			out[builder.Category(changes[i])] = changes[i+1]
		}
	}
	return out
}

func pickReply(picks map[builder.Category]string, alts map[builder.Category][]string) string {
	why := map[builder.Category]string{}
	for c := range picks {
		why[c] = "good value for " + string(c)
	}
	raw, _ := json.Marshal(map[string]any{"picks": picks, "why": why, "alternatives": alts})
	return "Here you go:\n" + string(raw)
}

type rig struct {
	chat    *scriptedChat
	prices  *fakePrices
	reader  *fakeReader
	learner *fakeLearner
	signer  pricing.Signer
	allowed atomic.Int32
	deny    bool
}

// newRig turns each fixture part into a Digikala search result for its
// category's default query (product id dkID(part), title "<maker> <model>")
// and a spec read that returns its specs.
func newRig(parts []fixturePart) *rig {
	r := &rig{
		chat:    &scriptedChat{replies: map[string][]string{}, errs: map[string]error{}},
		prices:  &fakePrices{products: map[int64]shop.Listing{}, searches: map[string][]shop.Listing{}},
		reader:  &fakeReader{results: map[int64]specread.Result{}, errs: map[int64]error{}},
		learner: &fakeLearner{},
		signer:  pricing.NewSigner("test-only-secret"),
	}
	for _, p := range parts {
		r.add(p)
	}
	return r
}

// add offers one more fixture part in its category's search.
func (r *rig) add(p fixturePart) {
	id := dkID(p.part.ID)
	price := p.price
	product := shop.Listing{Ref: dkRef(id), Title: strings.TrimSpace(p.part.Manufacturer + " " + p.part.Model),
		URL: "https://dk/" + p.part.ID, PriceTomans: &price, InStock: true}
	r.prices.products[id] = product
	q := defaultQueries[p.part.Category]
	r.prices.searches[q] = append(r.prices.searches[q], product)
	r.reader.results[id] = specread.Result{Specs: p.part.Specs, AIFields: builder.PresentFields(p.part.Specs), MatchesCategory: true}
}

func (r *rig) suggester() *Suggester {
	return NewSuggester(Options{
		Chat: r.chat, Shops: r.prices, Reader: r.reader,
		Signer: r.signer, Learner: r.learner,
		Now: func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) },
	})
}

func (r *rig) allow() bool {
	r.allowed.Add(1)
	return !r.deny
}

func needsFor(t *testing.T, budget int64, graphics bool) Needs {
	t.Helper()
	n, err := Needs{BudgetTomans: budget, NeedsGraphics: graphics}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *rig) run(t *testing.T, needs Needs) (Result, error) {
	t.Helper()
	return r.suggester().Suggest(context.Background(), needs, "en", r.allow)
}

func selectionFor(res Result, cat builder.Category) *builder.Selection {
	for i := range res.Selections {
		if res.Selections[i].Category == cat {
			return &res.Selections[i]
		}
	}
	return nil
}

// --- tests ---

func TestSuggestUsesOnlyDigikala(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, map[builder.Category][]string{
		builder.Storage:  {dk("ssd-b"), "p:404", dk("ssd-a")},
		builder.Graphics: {dk("gpu-7600")},
	})}
	needs := needsFor(t, 60_000_000, true)
	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range builder.Categories {
		if !slices.Contains(r.prices.queries, needs.Parts[c].Query) {
			t.Fatalf("did not search %s: %v", c, r.prices.queries)
		}
	}
	if len(r.prices.queries) != 8 {
		t.Fatalf("queries %v", r.prices.queries)
	}
	var payload struct {
		Categories map[builder.Category]struct {
			Candidates []struct{ ID string } `json:"candidates"`
		} `json:"categories"`
	}
	if err := json.Unmarshal([]byte(r.chat.calls["Step: pick"][0][1].Content), &payload); err != nil {
		t.Fatal(err)
	}
	for c, cat := range payload.Categories {
		for _, cand := range cat.Candidates {
			if !strings.HasPrefix(cand.ID, "p:") {
				t.Fatalf("%s candidate %s is not from Digikala", c, cand.ID)
			}
		}
	}
	if !res.Passing || len(res.Failures) != 0 {
		t.Fatalf("not passing: %+v", res.Failures)
	}
	if len(res.Selections) != 8 {
		t.Fatalf("got %d selections", len(res.Selections))
	}
	var total int64
	for _, s := range res.Selections {
		if s.CatalogID != "" || s.Offer == nil || s.Offer.Shop != "digikala" || s.CustomName == "" {
			t.Fatalf("bad selection %+v", s)
		}
		q, err := r.signer.Verify(s.OfferToken)
		if err != nil || q.ListingID != s.Offer.ListingID || q.PriceTomans == nil || *q.PriceTomans != *s.PriceTomans {
			t.Fatalf("token for %s: %+v %v", s.Category, q, err)
		}
		total += *s.PriceTomans
	}
	if total != res.TotalTomans || total > res.BudgetTomans || res.BudgetTomans != 60_000_000 || res.ShortTomans != 0 {
		t.Fatalf("totals: %d %+v", total, res)
	}
	if err := builder.ValidateSelections(res.Selections); err != nil {
		t.Fatal(err)
	}
	if res.Why[builder.CPU] == "" {
		t.Fatal("missing why")
	}
	if cpu := selectionFor(res, builder.CPU); cpu.Specs.Socket != "AM5" || offerID(cpu.Offer) != dkID("cpu-7600") {
		t.Fatalf("cpu %+v", cpu)
	}
	// Storage has no fields to read; the graphics alternative's specs were
	// never read, so it is not offered.
	alts := res.Alternatives[builder.Storage]
	if len(alts) != 1 || offerID(alts[0].Selection.Offer) != dkID("ssd-b") || alts[0].DeltaTomans != -500_000 || alts[0].Selection.OfferToken == "" {
		t.Fatalf("storage alternatives: %+v", alts)
	}
	if a := res.Alternatives[builder.Graphics]; len(a) != 0 {
		t.Fatalf("graphics alternatives: %+v", a)
	}
	if len(r.learner.got) != 8 {
		t.Fatalf("learned %d parts", len(r.learner.got))
	}
	sys := r.chat.calls["Step: pick"][0][0].Content
	if !strings.Contains(sys, "English") {
		t.Fatal("locale not in pick prompt")
	}
}

func TestCandidatesFilterAndKeepNearest(t *testing.T) {
	r := newRig(baseParts())
	needs := needsFor(t, 60_000_000, true)
	q := needs.Parts[builder.Graphics].Query
	price := int64(16_000_000)
	dup := r.prices.searches[q][0]
	r.prices.searches[q] = append(r.prices.searches[q],
		shop.Listing{Ref: dkRef(9002), Title: "out of stock", PriceTomans: &price, InStock: false},
		shop.Listing{Ref: dkRef(9003), Title: "no price", InStock: true},
		dup)
	for i := range 8 {
		p := int64(40_000_000 + i)
		r.prices.searches[q] = append(r.prices.searches[q], shop.Listing{Ref: dkRef(int64(9100 + i)), Title: "dear", PriceTomans: &p, InStock: true})
	}
	cands, err := r.suggester().candidates(context.Background(), needs)
	if err != nil {
		t.Fatal(err)
	}
	_, cands = priceTargets(needs, cands)
	g := cands[builder.Graphics]
	if len(g) != maxPerSource {
		t.Fatalf("%d graphics candidates", len(g))
	}
	seen := map[string]bool{}
	for i, c := range g {
		if c.id == "p:9002" || c.id == "p:9003" || seen[c.id] {
			t.Fatalf("bad candidate %s", c.id)
		}
		seen[c.id] = true
		if i > 0 && g[i-1].price() > c.price() {
			t.Fatal("not cheapest first")
		}
	}
	if !seen[dk("gpu-4060")] || !seen[dk("gpu-7600")] {
		t.Fatalf("nearest dropped: %v", seen)
	}
}

func TestPickRejectsUnknownIDs(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "graphics", "p:1"), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if n := r.chat.count("Step: pick"); n != 1 {
		t.Fatalf("%d pick calls", n)
	}
	// The unknown id is replaced by the cheapest graphics card.
	if g := selectionFor(res, builder.Graphics); !res.Passing || offerID(g.Offer) != dkID("gpu-7600") {
		t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
	}
}

func TestOverBudgetReportsShortfall(t *testing.T) {
	parts := baseParts()
	for i := range parts {
		switch parts[i].part.ID {
		case "gpu-4060":
			parts[i].price = 39_500_000
		case "gpu-7600":
			parts[i].price = 40_000_000
		}
	}
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	needs := needsFor(t, 60_000_000, true)
	needs.AcceptOver = true
	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	// Repair saves what it can, but the build stays over budget.
	if res.Passing || res.TotalTomans > 70_000_000 || res.ShortTomans != res.TotalTomans-60_000_000 || res.ShortTomans <= 0 ||
		!slices.Equal(res.Failures, []string{"budget"}) || r.chat.count("Step: pick") != 1 {
		t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
	}
}

func TestNoGraphicsNeedsIntegratedGraphics(t *testing.T) {
	noGPU := with(goodPicks, "graphics", "")
	t.Run("flag false", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.replies["Step: pick"] = []string{pickReply(with(noGPU, "cpu", dk("cpu-7500f")), nil)}
		res, err := r.run(t, needsFor(t, 60_000_000, false))
		if err != nil {
			t.Fatal(err)
		}
		// Go swaps in the CPU with integrated graphics.
		if !res.Passing || offerID(selectionFor(res, builder.CPU).Offer) != dkID("cpu-7600") {
			t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
		}
	})
	t.Run("flag true", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.replies["Step: pick"] = []string{pickReply(noGPU, nil)}
		res, err := r.run(t, needsFor(t, 60_000_000, false))
		if err != nil {
			t.Fatal(err)
		}
		if !res.Passing || selectionFor(res, builder.Graphics) != nil || len(res.Selections) != 7 {
			t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
		}
		if strings.Contains(r.chat.calls["Step: pick"][0][1].Content, dk("gpu-4060")+`"`) {
			t.Fatal("offered graphics cards")
		}
	})
}

func TestWarningsDoNotFail(t *testing.T) {
	parts := append(baseParts(), fp("psu-350", builder.Power, builder.Specs{Wattage: 350}, 2_000_000))
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "power", dk("psu-350")), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	warned := slices.ContainsFunc(res.Review.Checks, func(c builder.Check) bool { return c.Status == builder.StatusWarning })
	if !res.Passing || !warned || r.chat.count("Step: pick") != 1 {
		t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
	}
}

func TestAICallCap(t *testing.T) {
	t.Run("invalid picks", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.replies["Step: pick"] = []string{`{"picks":{}}`}
		_, err := r.run(t, needsFor(t, 60_000_000, true))
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
		if r.allowCount() > MaxAICalls {
			t.Fatalf("%d allow calls", r.allowCount())
		}
	})
	t.Run("spec reads", func(t *testing.T) {
		r := newRig(nil)
		needs := needsFor(t, 60_000_000, true)
		first, second := map[builder.Category]string{}, map[builder.Category]string{}
		price := int64(1_000_000)
		for i, c := range builder.Categories {
			a, b := int64(1000+2*i), int64(1001+2*i)
			r.prices.searches[needs.Parts[c].Query] = []shop.Listing{
				{Ref: dkRef(a), Title: "A " + string(c), PriceTomans: &price, InStock: true},
				{Ref: dkRef(b), Title: "B " + string(c), PriceTomans: &price, InStock: true},
			}
			r.prices.products[a] = r.prices.searches[needs.Parts[c].Query][0]
			r.prices.products[b] = r.prices.searches[needs.Parts[c].Query][1]
			first[c], second[c] = "p:"+dkRef(a).String(), "p:"+dkRef(b).String()
		}
		r.reader.results[1004] = specread.Result{Specs: builder.Specs{Socket: "AM4"}, MatchesCategory: true} // cpu
		r.reader.results[1002] = specread.Result{Specs: builder.Specs{Socket: "AM5"}, MatchesCategory: true} // motherboard
		_ = second
		r.chat.replies["Step: pick"] = []string{pickReply(first, nil)}
		if _, err := r.run(t, needs); err != nil {
			t.Fatal(err)
		}
		if r.allowCount() > MaxAICalls || r.chat.count("Step: pick") != 1 {
			t.Fatalf("%d allow calls, %d picks", r.allowCount(), r.chat.count("Step: pick"))
		}
	})
}

func TestCategoryMismatchFailsAttempt(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
	r := newRig(parts)
	needs := needsFor(t, 60_000_000, true)
	price := int64(16_000_000)
	r.prices.searches[needs.Parts[builder.Graphics].Query] = []shop.Listing{
		{Ref: dkRef(9001), Title: "a monitor", PriceTomans: &price, InStock: true},
		{Ref: dkRef(9003), Title: "RTX 4060", PriceTomans: &price, InStock: true},
	}
	r.reader.results[9001] = specread.Result{MatchesCategory: false}
	r.reader.results[9003] = specread.Result{Specs: builder.Specs{PowerWatts: 115}, MatchesCategory: true}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "graphics", "p:9001"), nil)}
	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	if g := selectionFor(res, builder.Graphics); g == nil || offerID(g.Offer) != 9003 {
		t.Fatalf("graphics %+v", g)
	}
	if slices.ContainsFunc(r.learner.got, func(c specverify.Candidate) bool { return refID(c.Ref) == 9001 }) {
		t.Fatalf("learned the monitor")
	}
}

func TestSuggestMapsFailures(t *testing.T) {
	t.Run("search error", func(t *testing.T) {
		r := newRig(baseParts())
		r.prices.searchErr = shop.ErrUnavailable
		if _, err := r.run(t, needsFor(t, 60_000_000, true)); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("no results", func(t *testing.T) {
		parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Case })
		r := newRig(parts)
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
		_, err := r.run(t, needsFor(t, 60_000_000, true))
		if !errors.Is(err, ErrUnavailable) || r.chat.count("Step: pick") != 0 {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("allow false", func(t *testing.T) {
		r := newRig(baseParts())
		r.deny = true
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
		if _, err := r.run(t, needsFor(t, 60_000_000, true)); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("err %v", err)
		}
		if r.chat.count("Step: pick") != 0 {
			t.Fatal("called the AI")
		}
	})
	t.Run("chat error", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.errs["Step: pick"] = errors.New("relay down")
		if _, err := r.run(t, needsFor(t, 60_000_000, true)); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("spec read relay down", func(t *testing.T) {
		r := newRig(baseParts())
		r.reader.errs[dkID("gpu-4060")] = specread.ErrUnavailable
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
		if _, err := r.run(t, needsFor(t, 60_000_000, true)); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
		if len(r.learner.got) != 0 {
			t.Fatalf("learned %+v", r.learner.got)
		}
	})
}

func TestAlternativeNeedsEveryField(t *testing.T) {
	r := newRig(nil)
	price := int64(16_000_000)
	cand := func(id int64) candidate {
		return candidate{id: "p:" + dkRef(id).String(), category: builder.Graphics, product: shop.Listing{Ref: dkRef(id), Title: "card", PriceTomans: &price}}
	}
	run := &run{s: r.suggester(), reads: map[readKey]specRead{
		{dkRef(9001), builder.Graphics}: {result: specread.Result{Specs: builder.Specs{PowerWatts: 170}, MatchesCategory: true}, known: true},
		{dkRef(9002), builder.Graphics}: {result: specread.Result{MatchesCategory: true}, known: true}, // read, but no fields
	}}
	if _, ok := run.knownSelection(cand(9001)); !ok {
		t.Fatal("fully read card not offered")
	}
	if _, ok := run.knownSelection(cand(9002)); ok {
		t.Fatal("card without fields offered")
	}
	if _, ok := run.knownSelection(cand(9003)); ok {
		t.Fatal("unread card offered")
	}
}

func TestSuggestPassesPreferences(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	n, err := Needs{BudgetTomans: 60_000_000, NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PriorityUpgrade, PriorityWifi}}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.run(t, n)
	if err != nil {
		t.Fatal(err)
	}
	payload := r.chat.calls["Step: pick"][0][1].Content
	if !strings.Contains(payload, `"tier":"premium"`) || !strings.Contains(payload, `"wifi"`) {
		t.Fatalf("payload lacks preferences: %s", payload)
	}
	if !slices.Equal(res.Tips, []string{"upgrade_psu"}) {
		t.Fatalf("tips %v", res.Tips)
	}
	plain, err := newRigWithPicks(t).run(t, needsFor(t, 60_000_000, true))
	if err != nil || plain.Tips == nil {
		t.Fatalf("tips must be non-nil: %v %v", plain.Tips, err)
	}
}

func newRigWithPicks(t *testing.T) *rig {
	t.Helper()
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	return r
}

// brandedParts gives the AMD CPUs real names and adds an Intel CPU.
func brandedParts() []fixturePart {
	parts := baseParts()
	for i := range parts {
		if parts[i].part.Category == builder.CPU {
			parts[i].part.Manufacturer, parts[i].part.Model = "AMD", "Ryzen "+parts[i].part.ID
		}
	}
	intel := fp("cpu-14400", builder.CPU, builder.Specs{Socket: "LGA1700", PowerWatts: 65, IntegratedGraphics: yes()}, 9_000_000)
	intel.part.Manufacturer, intel.part.Model = "Intel", "Core i5-14400"
	return append(parts, intel)
}

func TestSuggestFiltersByBrand(t *testing.T) {
	r := newRig(brandedParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	n, err := Needs{BudgetTomans: 60_000_000, NeedsGraphics: true, CPUBrand: "amd"}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(t, n); err != nil {
		t.Fatal(err)
	}
	payload := r.chat.calls["Step: pick"][0][1].Content
	if strings.Contains(payload, dk("cpu-14400")+`"`) || !strings.Contains(payload, dk("cpu-7600")+`"`) {
		t.Fatalf("brand not filtered: %s", payload)
	}
	if !slices.Contains(r.prices.queries, brandQuery(builder.CPU, defaultQueries[builder.CPU], "amd")) {
		t.Fatalf("did not search with the brand: %v", r.prices.queries)
	}
}

func TestSuggestBrandUnavailable(t *testing.T) {
	parts := slices.DeleteFunc(brandedParts(), func(p fixturePart) bool { return p.part.ID == "cpu-14400" })
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	n, err := Needs{BudgetTomans: 60_000_000, NeedsGraphics: true, CPUBrand: "intel"}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.run(t, n)
	if !errors.Is(err, ErrBrandUnavailable) {
		t.Fatalf("got %v", err)
	}
	if !slices.Contains(r.prices.queries, "پردازنده اینتل") {
		t.Fatalf("did not search with the brand: %v", r.prices.queries)
	}
	if r.chat.count("Step: pick") != 0 {
		t.Fatal("picked although the brand is unavailable")
	}
}

// --- repair, time limits, parallel reads ---

func TestRepairFixesSocketMismatch(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", dk("cpu-5600")), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passing || r.chat.count("Step: pick") != 1 {
		t.Fatalf("result %+v, %d picks", res, r.chat.count("Step: pick"))
	}
	if cpu := selectionFor(res, builder.CPU); cpu.Specs.Socket != "AM5" {
		t.Fatalf("cpu %+v", cpu)
	}
}

func TestRepairFixesBudget(t *testing.T) {
	t.Run("cheaper parts", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)} // 45.5M
		res, err := r.run(t, needsFor(t, 43_000_000, true))
		if err != nil {
			t.Fatal(err)
		}
		// Cheaper parts bring the build within budget without another pick.
		if !res.Passing || res.TotalTomans > 43_000_000 || r.chat.count("Step: pick") != 1 {
			t.Fatalf("passing %v total %d failures %v", res.Passing, res.TotalTomans, res.Failures)
		}
	})
	t.Run("every candidate over target", func(t *testing.T) {
		parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Case })
		parts = append(parts,
			fp("case-dear", builder.Case, builder.Specs{FormFactors: []string{"ATX"}}, 9_000_000),
			fp("case-dearer", builder.Case, builder.Specs{FormFactors: []string{"ATX"}}, 10_000_000))
		r := newRig(parts)
		r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "case", dk("case-dearer")), nil)}
		res, err := r.run(t, needsFor(t, 60_000_000, true))
		if err != nil {
			t.Fatal(err)
		}
		if c := selectionFor(res, builder.Case); c == nil {
			t.Fatalf("no case: %+v", res)
		}
	})
}

func TestRepairSkipsWrongCategory(t *testing.T) {
	r := newRig(baseParts())
	fans := fp("case-fans", builder.Case, builder.Specs{}, 500_000)
	r.add(fans)
	r.reader.results[dkID("case-fans")] = specread.Result{MatchesCategory: false}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "case", dk("case-fans")), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if c := selectionFor(res, builder.Case); !res.Passing || offerID(c.Offer) != dkID("case-a") {
		t.Fatalf("case %+v, result %+v", c, res)
	}
}

func TestRepairOfficeWithoutIGPU(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.ID == "cpu-7600" })
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "graphics", "", "cpu", dk("cpu-7500f")), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, false))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passing || !slices.Equal(res.Failures, []string{"display_output"}) || len(res.Selections) != 7 {
		t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
	}
}

func TestRepairReadCap(t *testing.T) {
	parts := baseParts()
	for i := range 5 {
		parts = append(parts, fp(fmt.Sprintf("cpu-am4-%d", i), builder.CPU, builder.Specs{Socket: "AM4", PowerWatts: 65}, int64(5_000_000+i)))
	}
	parts = append(parts, fp("mb-b550", builder.Motherboard, builder.Specs{Socket: "AM4", Memory: "DDR4", FormFactor: "ATX"}, 4_000_000))
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", dk("cpu-5600")), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	// 7 picked parts with fields, then 3 repair reads of AM4 CPUs; the
	// AM5 CPUs and other boards stay unread.
	if n := r.reader.count(); n != 7+maxRepairReads {
		t.Fatalf("%d reads", n)
	}
	if res.Passing || !slices.Contains(res.Failures, builder.RuleCPUSocket) {
		t.Fatalf("passing %v total %d short %d failures %v", res.Passing, res.TotalTomans, res.ShortTomans, res.Failures)
	}
}

// blockingChat never answers before the context ends.
type blockingChat struct{}

func (blockingChat) Chat(ctx context.Context, _ []llm.Message) (string, error) {
	<-ctx.Done()
	return "", ctx.Err()
}

func TestPickTimeoutIsAISlow(t *testing.T) {
	r := newRig(baseParts())
	s := r.suggester()
	s.o.Chat = blockingChat{}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := s.Suggest(ctx, needsFor(t, 60_000_000, true), "en", r.allow); !errors.Is(err, ErrAISlow) {
		t.Fatalf("err %v", err)
	}
}

func TestParallelReads(t *testing.T) {
	r := newRig(baseParts())
	r.reader.delay = 50 * time.Millisecond
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	start := time.Now()
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 250*time.Millisecond || !res.Passing || r.reader.count() != 7 {
		t.Fatalf("took %v, %d reads, %+v", took, r.reader.count(), res.Failures)
	}
}

// With low effort the relay's picks and agent steps take 3-14 s and now and
// then stall past 90 s (live test, 2026-12-11). Each call gets room well past
// a normal answer, the twin starts after a normal answer would have come, and
// after preload and a first agent step that stalls twice, the fallback pick
// still fits the 90 s request.
func TestPickTimeoutCoversSlowRelay(t *testing.T) {
	const request = 90 * time.Second
	if pickTimeout < 30*time.Second || hedgeDelay < 10*time.Second || hedgeDelay >= pickTimeout ||
		preloadTimeout+hedgeDelay+pickTimeout+pickFallbackTime > request {
		t.Fatalf("pickTimeout %v, hedgeDelay %v, preload %v, fallback %v", pickTimeout, hedgeDelay, preloadTimeout, pickFallbackTime)
	}
}

// stallOnce never answers its first call, then answers like next.
type stallOnce struct {
	next  *scriptedChat
	calls int
}

func (c *stallOnce) Chat(ctx context.Context, msgs []llm.Message) (string, error) {
	c.calls++
	if c.calls == 1 {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return c.next.Chat(ctx, msgs)
}

func TestStalledPickIsRetriedOnce(t *testing.T) {
	defer func(d time.Duration) { pickTimeout = d }(pickTimeout)
	pickTimeout = 30 * time.Millisecond
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	chat := &stallOnce{next: r.chat}
	s := r.suggester()
	s.o.Chat = chat
	res, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow)
	if err != nil || !res.Passing || chat.calls != 2 {
		t.Fatalf("err %v, passing %v, %d calls", err, res.Passing, chat.calls)
	}
}

// One read the relay never answers costs that candidate, not the build
// (dev logs, 2026-12-10: five reads took 4-7 s and one CPU read over 25 s).
func TestStalledReadIsReplaced(t *testing.T) {
	defer func(d time.Duration) { readTimeout = d }(readTimeout)
	readTimeout = 30 * time.Millisecond
	r := newRig(baseParts())
	r.reader.stall = map[int64]bool{dkID("cpu-7600"): true}
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	cpu := selectionFor(res, builder.CPU)
	if !res.Passing || cpu.Specs.Socket != "AM5" || cpu.Specs.PowerWatts != 65 {
		t.Fatalf("passing %v, cpu %+v, failures %v", res.Passing, cpu.Specs, res.Failures)
	}
}

// When the request itself runs out during the reads, the visitor hears the
// AI is slow.
func TestRequestDeadlineDuringReadsIsAISlow(t *testing.T) {
	r := newRig(baseParts())
	r.reader.stall = map[int64]bool{dkID("cpu-7600"): true}
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.suggester().Suggest(ctx, needsFor(t, 60_000_000, true), "en", r.allow); !errors.Is(err, ErrAISlow) {
		t.Fatalf("err %v", err)
	}
}

// effortChat records the reasoning effort each call asked for.
type effortChat struct {
	*scriptedChat
	efforts []string
}

func (e *effortChat) Chat(ctx context.Context, msgs []llm.Message) (string, error) {
	e.efforts = append(e.efforts, llm.ReasoningEffort(ctx))
	return e.scriptedChat.Chat(ctx, msgs)
}

// On the dev relay low effort and short reasons halve the pick (19-23 s to
// about 11 s, same picks; 2026-12-10).
func TestPickAsksForLowEffortAndShortReasons(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	chat := &effortChat{scriptedChat: r.chat}
	s := r.suggester()
	s.o.Chat = chat
	if _, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow); err != nil {
		t.Fatal(err)
	}
	if len(chat.efforts) != 1 || chat.efforts[0] != "low" {
		t.Fatalf("efforts %v", chat.efforts)
	}
	if !strings.Contains(pickSystem(needsFor(t, 60_000_000, true), "en"), "at most 10 words") {
		t.Fatal("pick prompt does not ask for short reasons")
	}
}

func TestPickPayloadIncludesKnownSpecs(t *testing.T) {
	price := int64(1)
	needs := needsFor(t, 60_000_000, true)
	cpu := candidate{id: "p:101", category: builder.CPU, slot: builder.CPU, product: shop.Listing{Ref: dkRef(101), Title: "CPU", PriceTomans: &price}}
	r := &run{needs: needs, reads: map[readKey]specRead{}, cands: map[builder.Category][]candidate{builder.CPU: {cpu}}}
	r.remember(cpu, specRead{known: true, result: specread.Result{Specs: builder.Specs{Socket: "AM5"}, MatchesCategory: true}})
	if message := r.pickMessages()[1].Content; !strings.Contains(message, `"specs":{"socket":"AM5"}`) {
		t.Fatalf("pick lacks stored CPU specs: %s", message)
	}
}

// offerID is the numeric listing id of a selection's offer.
func offerID(o *builder.Offer) int64 {
	id, _ := strconv.ParseInt(o.ListingID, 10, 64)
	return id
}
