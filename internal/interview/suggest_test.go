package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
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

type fakeCatalog struct {
	parts   []catalog.Part
	matched map[string]int64
}

func (f *fakeCatalog) Catalog(context.Context) ([]catalog.Part, error) {
	return slices.Clone(f.parts), nil
}

func (f *fakeCatalog) MatchCatalogPart(_ context.Context, partID string, productID int64) (bool, error) {
	if f.matched == nil {
		f.matched = map[string]int64{}
	}
	f.matched[partID] = productID
	for i := range f.parts {
		if f.parts[i].ID == partID {
			f.parts[i].DigikalaProductID = productID
		}
	}
	return true, nil
}

type fakePrices struct {
	products   map[int64]pricing.Product
	searches   map[string][]pricing.Product
	searchErr  error
	productErr error
	queries    []string
}

func (f *fakePrices) Search(_ context.Context, q string) ([]pricing.Product, error) {
	f.queries = append(f.queries, q)
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.searches[q], nil
}

func (f *fakePrices) Product(_ context.Context, id int64) (pricing.Product, error) {
	if f.productErr != nil {
		return pricing.Product{}, f.productErr
	}
	p, ok := f.products[id]
	if !ok {
		return pricing.Product{}, pricing.ErrNotFound
	}
	return p, nil
}

func (f *fakePrices) Specs(_ context.Context, id int64) (pricing.ProductSpecs, error) {
	return pricing.ProductSpecs{Title: f.products[id].Title}, nil
}

// fakeReader mimics specread.Reader: categories without fields need no AI
// call; others ask allow once.
type fakeReader struct {
	results map[int64]specread.Result
	errs    map[int64]error
	reads   []int64
}

func (f *fakeReader) Read(ctx context.Context, id int64, cat builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (specread.Result, error) {
	if len(builder.CategoryFields(cat)) == 0 {
		return specread.Result{MatchesCategory: true}, nil
	}
	if _, err := load(ctx); err != nil {
		return specread.Result{}, specread.ErrSourceUnavailable
	}
	if !allow() {
		return specread.Result{}, specread.ErrRateLimited
	}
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

func (f *fakeLearner) Learn(c specverify.Candidate) { f.got = append(f.got, c) }

// --- fixtures ---

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

type fixturePart struct {
	part  catalog.Part
	price int64
}

func fp(id string, cat builder.Category, specs builder.Specs, price int64) fixturePart {
	return fixturePart{catalog.Part{ID: id, Category: cat, Manufacturer: "Maker", Model: id, Specs: specs, Origin: catalog.OriginSeed}, price}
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

var goodPicks = map[builder.Category]string{
	builder.CPU: "c:cpu-7600", builder.Motherboard: "c:mb-b650", builder.Memory: "c:mem-a",
	builder.Storage: "c:ssd-a", builder.Graphics: "c:gpu-4060", builder.Power: "c:psu-650",
	builder.Case: "c:case-a", builder.Cooler: "c:cool-a",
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
	catalog *fakeCatalog
	prices  *fakePrices
	reader  *fakeReader
	learner *fakeLearner
	signer  pricing.Signer
	allowed int
	deny    bool
}

// newRig gives each fixture part a Digikala product id (100, 101, ...) unless
// unmatched lists it.
func newRig(parts []fixturePart, unmatched ...string) *rig {
	r := &rig{
		chat:    &scriptedChat{replies: map[string][]string{}, errs: map[string]error{}},
		catalog: &fakeCatalog{},
		prices:  &fakePrices{products: map[int64]pricing.Product{}, searches: map[string][]pricing.Product{}},
		reader:  &fakeReader{results: map[int64]specread.Result{}, errs: map[int64]error{}},
		learner: &fakeLearner{},
		signer:  pricing.NewSigner("test-only-secret"),
	}
	for i, p := range parts {
		id := int64(100 + i)
		price := p.price
		r.prices.products[id] = pricing.Product{ID: id, Title: "DK " + p.part.ID, URL: "https://dk/" + p.part.ID, PriceTomans: &price, InStock: true}
		if !slices.Contains(unmatched, p.part.ID) {
			p.part.DigikalaProductID = id
		}
		r.catalog.parts = append(r.catalog.parts, p.part)
	}
	return r
}

func (r *rig) suggester() *Suggester {
	return NewSuggester(Options{
		Chat: r.chat, Catalog: r.catalog, Prices: r.prices, Tables: r.prices, Reader: r.reader,
		Signer: r.signer, Learner: r.learner,
		Now: func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) },
	})
}

func (r *rig) allow() bool {
	r.allowed++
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

func TestSuggestUsesCatalogFirst(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, map[builder.Category][]string{
		builder.Graphics: {"c:gpu-7600", "d:404", "c:gpu-4060"},
		builder.Power:    {"c:psu-550"},
	})}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.prices.queries) != 0 {
		t.Fatalf("searched Digikala: %v", r.prices.queries)
	}
	if r.chat.count("Step: match") != 0 {
		t.Fatal("matched although every part has a product")
	}
	if !res.Passing || len(res.Failures) != 0 {
		t.Fatalf("not passing: %+v", res.Failures)
	}
	if len(res.Selections) != 8 {
		t.Fatalf("got %d selections", len(res.Selections))
	}
	var total int64
	for _, s := range res.Selections {
		if s.CatalogID == "" || s.PriceSource != builder.PriceDigikala || s.Digikala == nil {
			t.Fatalf("bad selection %+v", s)
		}
		q, err := r.signer.Verify(s.DigikalaToken)
		if err != nil || q.ProductID != s.Digikala.ProductID || q.PriceTomans == nil || *q.PriceTomans != *s.PriceTomans {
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
	alts := res.Alternatives[builder.Graphics]
	if len(alts) != 1 || alts[0].Selection.CatalogID != "gpu-7600" || alts[0].DeltaTomans != -1_000_000 || alts[0].Selection.DigikalaToken == "" {
		t.Fatalf("graphics alternatives: %+v", alts)
	}
	if a := res.Alternatives[builder.Power]; len(a) != 1 || a[0].DeltaTomans != -1_000_000 {
		t.Fatalf("power alternatives: %+v", a)
	}
	if len(r.learner.got) != 0 {
		t.Fatal("learned catalog parts")
	}
	sys := r.chat.calls["Step: pick"][0][0].Content
	if !strings.Contains(sys, "English") {
		t.Fatal("locale not in pick prompt")
	}
}

func TestSuggestSearchesWhenCatalogIsThin(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
	r := newRig(parts)
	price := int64(16_000_000)
	needs := needsFor(t, 60_000_000, true)
	query := needs.Parts[builder.Graphics].Query
	r.prices.searches[query] = []pricing.Product{
		{ID: 9001, Title: "کارت گرافیک RTX 4060", PriceTomans: &price, InStock: true},
		{ID: 9002, Title: "out of stock", PriceTomans: &price, InStock: false},
		{ID: 100, Title: "already a catalog part", PriceTomans: &price, InStock: true},
	}
	r.prices.products[9001] = r.prices.searches[query][0]
	r.reader.results[9001] = specread.Result{Specs: builder.Specs{PowerWatts: 170}, AIFields: []string{"powerWatts"}, MatchesCategory: true}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "graphics", "d:9001"), nil)}

	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.prices.queries, []string{query}) {
		t.Fatalf("queries %v", r.prices.queries)
	}
	payload := r.chat.calls["Step: pick"][0][1].Content
	if strings.Contains(payload, "d:9002") || strings.Contains(payload, "d:100") || !strings.Contains(payload, "d:9001") {
		t.Fatalf("bad candidates: %s", payload)
	}
	g := selectionFor(res, builder.Graphics)
	if g == nil || g.CatalogID != "" || g.CustomName != "کارت گرافیک RTX 4060" || g.Specs.PowerWatts != 170 ||
		!slices.Equal(g.AIFields, []string{"powerWatts"}) || g.Digikala.ProductID != 9001 {
		t.Fatalf("graphics selection %+v", g)
	}
	if !res.Passing {
		t.Fatalf("failures %v", res.Failures)
	}
	if len(r.learner.got) != 1 || r.learner.got[0].ProductID != 9001 || r.learner.got[0].Category != builder.Graphics ||
		r.learner.got[0].Specs.PowerWatts != 170 {
		t.Fatalf("learned %+v", r.learner.got)
	}
}

func TestMatchStoresOnlyOfferedIDs(t *testing.T) {
	r := newRig(baseParts(), "cpu-7600", "mb-b650")
	r.prices.searches["Maker cpu-7600"] = []pricing.Product{{ID: 501, Title: "Ryzen 5 7600"}}
	r.prices.searches["Maker mb-b650"] = []pricing.Product{{ID: 601, Title: "B650"}}
	five := int64(7_000_000)
	r.prices.products[601] = pricing.Product{ID: 601, Title: "B650", PriceTomans: &five, InStock: true}
	r.chat.replies["Step: match"] = []string{`{"matches":{"cpu-7600": 999, "mb-b650": 601}}`}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", "c:cpu-7500f"), nil)}

	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.catalog.matched) != 1 || r.catalog.matched["mb-b650"] != 601 {
		t.Fatalf("matched %v", r.catalog.matched)
	}
	match := r.chat.calls["Step: match"][0][1].Content
	if !strings.Contains(match, "cpu-7600") || !strings.Contains(match, "501") {
		t.Fatalf("match payload %s", match)
	}
	pick := r.chat.calls["Step: pick"][0][1].Content
	if strings.Contains(pick, "c:cpu-7600") || !strings.Contains(pick, "c:mb-b650") {
		t.Fatalf("pick payload %s", pick)
	}
	if mb := selectionFor(res, builder.Motherboard); mb == nil || mb.Digikala.ProductID != 601 {
		t.Fatalf("motherboard %+v", mb)
	}
}

func TestPickRejectsUnknownIDs(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{
		pickReply(with(goodPicks, "graphics", "d:1"), nil),
		pickReply(goodPicks, nil),
	}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if n := r.chat.count("Step: pick"); n != 2 {
		t.Fatalf("%d pick calls", n)
	}
	if !res.Passing {
		t.Fatalf("failures %v", res.Failures)
	}
	retry := r.chat.calls["Step: pick"][1]
	if len(retry) != 4 || retry[2].Role != "assistant" || !strings.Contains(retry[3].Content, "graphics") {
		t.Fatalf("retry messages %+v", retry)
	}
}

func TestRetryFixesMismatch(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{
		pickReply(with(goodPicks, "cpu", "c:cpu-5600"), nil),
		pickReply(goodPicks, nil),
	}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	calls := r.chat.calls["Step: pick"]
	if len(calls) != 2 || !strings.Contains(calls[1][3].Content, builder.RuleCPUSocket) {
		t.Fatalf("retry %+v", calls)
	}
	if !res.Passing || selectionFor(res, builder.CPU).CatalogID != "cpu-7600" {
		t.Fatalf("result %+v", res)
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
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	if res.Passing || res.TotalTomans != 70_000_000 || res.ShortTomans != 10_000_000 || !slices.Contains(res.Failures, "budget") {
		t.Fatalf("result %+v", res)
	}
	if n := r.chat.count("Step: pick"); n != 2 {
		t.Fatalf("%d pick calls", n)
	}
	if retry := r.chat.calls["Step: pick"][1][3].Content; !strings.Contains(retry, "budget") || !strings.Contains(retry, "10000000") {
		t.Fatalf("retry message %q", retry)
	}
}

func TestNoGraphicsNeedsIntegratedGraphics(t *testing.T) {
	noGPU := with(goodPicks, "graphics", "")
	t.Run("flag false", func(t *testing.T) {
		r := newRig(baseParts())
		r.chat.replies["Step: pick"] = []string{pickReply(with(noGPU, "cpu", "c:cpu-7500f"), nil)}
		res, err := r.run(t, needsFor(t, 60_000_000, false))
		if err != nil {
			t.Fatal(err)
		}
		if res.Passing || !slices.Contains(res.Failures, "display_output") {
			t.Fatalf("result %+v", res)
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
			t.Fatalf("result %+v", res)
		}
		if strings.Contains(r.chat.calls["Step: pick"][0][1].Content, "gpu-4060") {
			t.Fatal("offered graphics cards")
		}
	})
}

func TestWarningsDoNotFail(t *testing.T) {
	parts := append(baseParts(), fp("psu-350", builder.Power, builder.Specs{Wattage: 350}, 2_000_000))
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "power", "c:psu-350"), nil)}
	res, err := r.run(t, needsFor(t, 60_000_000, true))
	if err != nil {
		t.Fatal(err)
	}
	warned := slices.ContainsFunc(res.Review.Checks, func(c builder.Check) bool { return c.Status == builder.StatusWarning })
	if !res.Passing || !warned || r.chat.count("Step: pick") != 1 {
		t.Fatalf("result %+v", res)
	}
}

func TestAICallCap(t *testing.T) {
	t.Run("invalid picks", func(t *testing.T) {
		r := newRig(baseParts(), "cpu-7600")
		r.prices.searches["Maker cpu-7600"] = []pricing.Product{{ID: 501, Title: "Ryzen 5 7600"}}
		r.chat.replies["Step: match"] = []string{`{"matches":{}}`}
		r.chat.replies["Step: pick"] = []string{`{"picks":{}}`}
		_, err := r.run(t, needsFor(t, 60_000_000, true))
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
		if n := r.chat.count("Step: pick"); n != 2 {
			t.Fatalf("%d pick calls", n)
		}
		if r.allowed > MaxAICalls {
			t.Fatalf("%d allow calls", r.allowed)
		}
	})
	t.Run("spec reads", func(t *testing.T) {
		r := newRig(nil)
		needs := needsFor(t, 60_000_000, true)
		first, second := map[builder.Category]string{}, map[builder.Category]string{}
		price := int64(1_000_000)
		for i, c := range builder.Categories {
			a, b := int64(1000+2*i), int64(1001+2*i)
			r.prices.searches[needs.Parts[c].Query] = []pricing.Product{
				{ID: a, Title: "A " + string(c), PriceTomans: &price, InStock: true},
				{ID: b, Title: "B " + string(c), PriceTomans: &price, InStock: true},
			}
			r.prices.products[a] = r.prices.searches[needs.Parts[c].Query][0]
			r.prices.products[b] = r.prices.searches[needs.Parts[c].Query][1]
			first[c], second[c] = fmt.Sprintf("d:%d", a), fmt.Sprintf("d:%d", b)
		}
		r.reader.results[1004] = specread.Result{Specs: builder.Specs{Socket: "AM4"}, MatchesCategory: true} // cpu
		r.reader.results[1002] = specread.Result{Specs: builder.Specs{Socket: "AM5"}, MatchesCategory: true} // motherboard
		r.chat.replies["Step: pick"] = []string{pickReply(first, nil), pickReply(second, nil)}
		res, err := r.run(t, needs)
		if err != nil {
			t.Fatal(err)
		}
		if r.allowed != MaxAICalls || r.chat.count("Step: pick") != 2 {
			t.Fatalf("%d allow calls, %d picks", r.allowed, r.chat.count("Step: pick"))
		}
		// The retry's last reads were capped, so it is not usable: the
		// first attempt comes back with its failure.
		if res.Passing || !slices.Equal(res.Failures, []string{builder.RuleCPUSocket}) ||
			selectionFor(res, builder.CPU).Digikala.ProductID != 1004 {
			t.Fatalf("result %+v", res)
		}
	})
}

func TestCategoryMismatchFailsAttempt(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
	r := newRig(parts)
	needs := needsFor(t, 60_000_000, true)
	price := int64(16_000_000)
	r.prices.searches[needs.Parts[builder.Graphics].Query] = []pricing.Product{
		{ID: 9001, Title: "a monitor", PriceTomans: &price, InStock: true},
		{ID: 9003, Title: "RTX 4060", PriceTomans: &price, InStock: true},
	}
	r.reader.results[9001] = specread.Result{MatchesCategory: false}
	r.chat.replies["Step: pick"] = []string{
		pickReply(with(goodPicks, "graphics", "d:9001"), nil),
		pickReply(with(goodPicks, "graphics", "d:9003"), nil),
	}
	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	if g := selectionFor(res, builder.Graphics); g == nil || g.Digikala.ProductID != 9003 {
		t.Fatalf("graphics %+v", g)
	}
	if len(r.learner.got) != 1 || r.learner.got[0].ProductID != 9003 {
		t.Fatalf("learned %+v", r.learner.got)
	}
}

func TestSuggestMapsFailures(t *testing.T) {
	t.Run("search error", func(t *testing.T) {
		parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
		r := newRig(parts)
		r.prices.searchErr = pricing.ErrUnavailable
		if _, err := r.run(t, needsFor(t, 60_000_000, true)); !errors.Is(err, ErrUnavailable) {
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
	t.Run("products not found", func(t *testing.T) {
		r := newRig(baseParts())
		r.prices.products = nil // every product lookup: not found
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
		_, err := r.run(t, needsFor(t, 60_000_000, true))
		if !errors.Is(err, ErrUnavailable) || r.chat.count("Step: pick") != 0 {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("product error", func(t *testing.T) {
		r := newRig(baseParts())
		r.prices.productErr = pricing.ErrUnavailable
		r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
		_, err := r.run(t, needsFor(t, 60_000_000, true))
		if !errors.Is(err, ErrUnavailable) || r.chat.count("Step: pick") != 0 {
			t.Fatalf("err %v", err)
		}
	})
	t.Run("spec read relay down", func(t *testing.T) {
		parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
		r := newRig(parts)
		needs := needsFor(t, 60_000_000, true)
		price := int64(16_000_000)
		r.prices.searches[needs.Parts[builder.Graphics].Query] = []pricing.Product{{ID: 9001, Title: "RTX 4060", PriceTomans: &price, InStock: true}}
		r.prices.products[9001] = r.prices.searches[needs.Parts[builder.Graphics].Query][0]
		r.reader.errs[9001] = specread.ErrUnavailable
		r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "graphics", "d:9001"), nil)}
		if _, err := r.run(t, needs); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("err %v", err)
		}
		if len(r.learner.got) != 0 {
			t.Fatalf("learned %+v", r.learner.got)
		}
	})
}

func TestMatchRemembersNoMatch(t *testing.T) {
	r := newRig(append(baseParts(), fp("mem-c", builder.Memory, builder.Specs{Memory: "DDR5"}, 3_000_000)), "cpu-7600", "mb-b650", "mem-c")
	r.prices.searches["Maker cpu-7600"] = []pricing.Product{{ID: 501, Title: "Ryzen 5 7600"}}
	r.prices.searches["Maker mb-b650"] = []pricing.Product{{ID: 601, Title: "B650"}}
	price := int64(7_000_000)
	r.prices.products[601] = pricing.Product{ID: 601, Title: "B650", PriceTomans: &price, InStock: true}
	r.chat.replies["Step: match"] = []string{`{"matches":{"cpu-7600": null, "mb-b650": 601}}`}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", "c:cpu-7500f"), nil)}
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	s := NewSuggester(Options{Chat: r.chat, Catalog: r.catalog, Prices: r.prices, Tables: r.prices, Reader: r.reader,
		Signer: r.signer, Learner: r.learner, Now: func() time.Time { return now }})
	needs := needsFor(t, 60_000_000, true)
	for i := range 2 {
		if _, err := s.Suggest(context.Background(), needs, "en", r.allow); err != nil {
			t.Fatalf("suggest %d: %v", i, err)
		}
	}
	// mem-c found nothing; cpu-7600 was answered null; mb-b650 was matched.
	want := []string{"Maker mb-b650", "Maker cpu-7600", "Maker mem-c"}
	if !slices.Equal(r.prices.queries, want) || r.chat.count("Step: match") != 1 {
		t.Fatalf("queries %v, %d match calls", r.prices.queries, r.chat.count("Step: match"))
	}
	now = now.Add(25 * time.Hour)
	if _, err := s.Suggest(context.Background(), needs, "en", r.allow); err != nil {
		t.Fatal(err)
	}
	if r.chat.count("Step: match") != 2 || len(r.prices.queries) != 5 {
		t.Fatalf("after TTL: queries %v, %d match calls", r.prices.queries, r.chat.count("Step: match"))
	}
}

func TestMatchSearchesAtMostTwelve(t *testing.T) {
	var parts []fixturePart
	var unmatched []string
	for i := range 15 {
		id := fmt.Sprintf("ssd-%02d", i)
		parts = append(parts, fp(id, builder.Storage, builder.Specs{}, 3_000_000))
		unmatched = append(unmatched, id)
	}
	r := newRig(append(parts, baseParts()...), unmatched...)
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	if _, err := r.run(t, needsFor(t, 60_000_000, true)); err != nil {
		t.Fatal(err)
	}
	if n := len(r.prices.queries); n != maxMatchParts {
		t.Fatalf("%d searches: %v", n, r.prices.queries)
	}
}

func TestAttemptTieBreak(t *testing.T) {
	cheap := &attempt{failures: []string{"budget"}, warning: true}
	cheap.review.TotalTomans = 1
	dear := &attempt{failures: []string{"budget"}}
	dear.review.TotalTomans = 2
	if !cheap.better(dear) {
		t.Fatal("failing attempts: lower total must win over no warning")
	}
	warned := &attempt{warning: true}
	warned.review.TotalTomans = 1
	clean := &attempt{}
	clean.review.TotalTomans = 2
	if !clean.better(warned) {
		t.Fatal("passing attempts: no warning must win")
	}
}

func TestAlternativeNeedsEveryField(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.Graphics })
	r := newRig(parts)
	needs := needsFor(t, 60_000_000, true)
	price := int64(16_000_000)
	q := needs.Parts[builder.Graphics].Query
	r.prices.searches[q] = []pricing.Product{
		{ID: 9001, Title: "RTX 4060", PriceTomans: &price, InStock: true},
		{ID: 9002, Title: "RX 7600", PriceTomans: &price, InStock: true},
	}
	r.reader.results[9001] = specread.Result{Specs: builder.Specs{PowerWatts: 170}, AIFields: []string{"powerWatts"}, MatchesCategory: true}
	r.reader.results[9002] = specread.Result{MatchesCategory: true} // read, but no fields
	r.chat.replies["Step: pick"] = []string{
		pickReply(with(goodPicks, "graphics", "d:9002", "cpu", "c:cpu-5600"), nil), // mismatch: both reads happen
		pickReply(with(goodPicks, "graphics", "d:9001"), map[builder.Category][]string{builder.Graphics: {"d:9002"}}),
	}
	res, err := r.run(t, needs)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passing || len(res.Alternatives[builder.Graphics]) != 0 {
		t.Fatalf("result %+v", res.Alternatives)
	}
}

// failSecondPick fails the retry pick as the relay would on an outage.
type failSecondPick struct{ *scriptedChat }

func (f failSecondPick) Chat(ctx context.Context, msgs []llm.Message) (string, error) {
	if step, _, _ := strings.Cut(msgs[0].Content, "\n"); step == "Step: pick" && f.count(step) >= 1 {
		return "", errors.New("relay down")
	}
	return f.scriptedChat.Chat(ctx, msgs)
}

func TestRetryFailureKeepsFirstAttempt(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", "c:cpu-5600"), nil)}
	s := r.suggester()
	s.o.Chat = failSecondPick{r.chat}
	res, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow)
	if err != nil {
		t.Fatalf("err %v", err)
	}
	if res.Passing || !slices.Equal(res.Failures, []string{builder.RuleCPUSocket}) {
		t.Fatalf("result %+v", res)
	}
}

func TestSuggestPassesPreferences(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	n, err := Needs{BudgetTomans: 60_000_000, NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PriorityQuiet, PriorityPowerCuts}}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.run(t, n)
	if err != nil {
		t.Fatal(err)
	}
	payload := r.chat.calls["Step: pick"][0][1].Content
	if !strings.Contains(payload, `"tier":"premium"`) || !strings.Contains(payload, `"quiet"`) {
		t.Fatalf("payload lacks preferences: %s", payload)
	}
	if !slices.Equal(res.Tips, []string{"ups"}) {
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
	if strings.Contains(payload, "c:cpu-14400") || !strings.Contains(payload, "c:cpu-7600") {
		t.Fatalf("brand not filtered: %s", payload)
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

// When the catalog's CPUs and motherboards cannot form a working platform,
// the platform parts are searched on Digikala even though the catalog is not
// thin, so the pick has parts that fit together.
func TestSuggestSearchesPlatformWhenCatalogCannotFit(t *testing.T) {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool {
		return p.part.Category == builder.Motherboard || p.part.Category == builder.Memory
	})
	parts = append(parts,
		fp("mb-h610", builder.Motherboard, builder.Specs{Socket: "LGA1700", Memory: "DDR4", FormFactor: "MATX"}, 5_000_000),
		fp("mb-b760", builder.Motherboard, builder.Specs{Socket: "LGA1700", Memory: "DDR4", FormFactor: "MATX"}, 7_000_000),
		fp("mem-d4a", builder.Memory, builder.Specs{Memory: "DDR4"}, 3_000_000),
		fp("mem-d4b", builder.Memory, builder.Specs{Memory: "DDR4"}, 3_500_000),
	)
	r := newRig(parts)
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	needs := needsFor(t, 60_000_000, false)
	_, _ = r.run(t, needs)
	for _, c := range []builder.Category{builder.CPU, builder.Motherboard, builder.Memory} {
		if !slices.Contains(r.prices.queries, needs.Parts[c].Query) {
			t.Errorf("did not search %s: %v", c, r.prices.queries)
		}
	}
	for _, c := range []builder.Category{builder.Case, builder.Storage, builder.Power} {
		if slices.Contains(r.prices.queries, needs.Parts[c].Query) {
			t.Errorf("searched %s although the catalog has enough", c)
		}
	}
}

// A coherent catalog platform still needs no search.
func TestSuggestCoherentPlatformSkipsSearch(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	if _, err := r.run(t, needsFor(t, 60_000_000, false)); err != nil {
		t.Fatal(err)
	}
	if len(r.prices.queries) != 0 {
		t.Fatalf("searched: %v", r.prices.queries)
	}
}
