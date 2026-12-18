package httpapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
)

const testOrigin = "https://shop.example"

var testSigner = pricing.NewSigner(strings.Repeat("x", 32))

type fakeSource struct {
	mu        sync.Mutex
	queries   []string
	searchErr error
	results   []shop.Listing
	products  map[int64]shop.Listing
	errs      map[int64]error
	requested []int64
}

func dkRef(id int64) shop.Ref { return shop.Ref{Shop: "digikala", ID: strconv.FormatInt(id, 10)} }

func (f *fakeSource) Search(_ context.Context, query string) ([]shop.Listing, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, query)
	if f.searchErr != nil {
		return nil, []string{"digikala"}
	}
	return f.results, nil
}

func (f *fakeSource) Specs(context.Context, shop.Ref) (shop.ProductSpecs, error) {
	return shop.ProductSpecs{}, nil
}

func (f *fakeSource) Listing(_ context.Context, ref shop.Ref) (shop.Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := strconv.ParseInt(ref.ID, 10, 64)
	f.requested = append(f.requested, id)
	if err := f.errs[id]; err != nil {
		return shop.Listing{}, err
	}
	return f.products[id], nil
}

func tomans(v int64) *int64 { return &v }

func pricesMux(source Shops) *http.ServeMux {
	mux := http.NewServeMux()
	RegisterPrices(mux, source, testSigner, testOrigin)
	return mux
}

func priceCall(mux http.Handler, method, path, body, remote string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", testOrigin)
	if remote != "" {
		r.RemoteAddr = remote
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func searchPath(q string) string {
	return "/api/prices/search?" + url.Values{"q": {q}}.Encode()
}

func expectError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), `"error":"`+code+`"`) {
		t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

// sameQuote compares quotes by their JSON form, which is what clients see.
func sameQuote(t *testing.T, got, want builder.Offer) {
	t.Helper()
	a, _ := json.Marshal(got)
	b, _ := json.Marshal(want)
	if string(a) != string(b) {
		t.Fatalf("quote\n got %s\nwant %s", a, b)
	}
}

func TestSearchValidatesQuery(t *testing.T) {
	fake := &fakeSource{}
	mux := pricesMux(fake)
	for _, q := range []string{"", "   ", strings.Repeat("ب", 101)} {
		expectError(t, priceCall(mux, "GET", searchPath(q), "", ""), 400, "invalid_query")
	}
	expectError(t, priceCall(mux, "GET", "/api/prices/search", "", ""), 400, "invalid_query")
	if len(fake.queries) != 0 {
		t.Fatalf("source called for invalid queries: %q", fake.queries)
	}
	w := priceCall(mux, "GET", searchPath("  رایزن ۵  ۷۶۰۰ "), "", "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	if !reflect.DeepEqual(fake.queries, []string{"رایزن 5 7600"}) {
		t.Fatalf("normalized query: %q", fake.queries)
	}
	if strings.TrimSpace(w.Body.String()) != `{"parts":[],"failedShops":[]}` {
		t.Fatalf("empty result: %s", w.Body)
	}
	priceCall(mux, "GET", searchPath("٣٢ گیگ "+strings.Repeat("a", 90)), "", "")
	if got := fake.queries[1]; got != "32 گیگ "+strings.Repeat("a", 90) {
		t.Fatalf("arabic digits: %q", got)
	}
}

func TestSearchReturnsSignedQuotes(t *testing.T) {
	fake := &fakeSource{results: []shop.Listing{
		{Ref: dkRef(7), Title: "Ryzen 5 7600", URL: "https://www.digikala.com/product/dkp-7/", Image: "https://dkstatics-public.digikala.com/7.jpg", PriceTomans: tomans(9_000_000), InStock: true},
		{Ref: dkRef(8), Title: "Old board"},
	}}
	before := time.Now().Add(-time.Second)
	w := priceCall(pricesMux(fake), "GET", searchPath("ryzen"), "", "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var body struct {
		Parts []struct {
			Offers []signedOffer `json:"offers"`
		} `json:"parts"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Parts) != 2 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
	var products []signedOffer
	for _, part := range body.Parts {
		products = append(products, part.Offers...)
	}
	for i, item := range products {
		verified, err := testSigner.Verify(item.Token)
		if err != nil {
			t.Fatalf("product %d token: %v", i, err)
		}
		sameQuote(t, verified, item.Offer)
		sameQuote(t, item.Offer, pricing.Refresh(nil, fake.results[i], item.Offer.CheckedAt))
		if item.Offer.CheckedAt.Before(before) {
			t.Fatalf("checkedAt %v", item.Offer.CheckedAt)
		}
	}
	if q := products[1].Offer; q.PriceTomans != nil || q.InStock {
		t.Fatalf("unpriced product became priced: %+v", q)
	}
}

func TestQuoteRefreshesWithPrevious(t *testing.T) {
	fetched := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	previous := builder.Offer{Shop: "digikala", ListingID: "7", Title: "Ryzen", URL: "https://www.digikala.com/product/dkp-7/", PriceTomans: tomans(9_500_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched}
	fake := &fakeSource{products: map[int64]shop.Listing{7: {Ref: dkRef(7), Title: "Ryzen 5"}}}
	w := priceCall(pricesMux(fake), "POST", "/api/prices/quote", `{"items":[{"ref":"digikala:7","previous":"`+testSigner.Sign(previous)+`"}]}`, "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var body struct {
		Quotes []signedOffer `json:"quotes"`
		Failed []shop.Ref    `json:"failed"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Quotes) != 1 || body.Failed == nil || len(body.Failed) != 0 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
	q := body.Quotes[0].Offer
	if q.PriceTomans == nil || *q.PriceTomans != 9_500_000 || !q.FetchedAt.Equal(fetched) || q.InStock || q.Title != "Ryzen 5" || !q.CheckedAt.After(fetched) {
		t.Fatalf("refreshed quote: %+v", q)
	}
	verified, err := testSigner.Verify(body.Quotes[0].Token)
	if err != nil {
		t.Fatal(err)
	}
	sameQuote(t, verified, q)
}

func TestQuoteReportsPartialFailures(t *testing.T) {
	fetched := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	gone := builder.Offer{Shop: "digikala", ListingID: "9", Title: "Gone", PriceTomans: tomans(4_000_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched}
	fake := &fakeSource{
		products: map[int64]shop.Listing{7: {Ref: dkRef(7), Title: "OK", PriceTomans: tomans(1_000), InStock: true}},
		errs:     map[int64]error{8: shop.ErrUnavailable, 9: shop.ErrNotFound, 10: shop.ErrNotFound},
	}
	body := `{"items":[{"ref":"digikala:7"},{"ref":"digikala:8"},{"ref":"digikala:9","previous":"` + testSigner.Sign(gone) + `"},{"ref":"digikala:10"}]}`
	w := priceCall(pricesMux(fake), "POST", "/api/prices/quote", body, "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var result struct {
		Quotes []signedOffer `json:"quotes"`
		Failed []shop.Ref    `json:"failed"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Quotes) != 2 || !reflect.DeepEqual(result.Failed, []shop.Ref{dkRef(8), dkRef(10)}) {
		t.Fatalf("result %s", w.Body)
	}
	ok := result.Quotes[0].Offer
	if ok.ListingID != "7" || ok.PriceTomans == nil || *ok.PriceTomans != 1_000 || !ok.InStock {
		t.Fatalf("product 7: %+v", ok)
	}
	sameQuote(t, result.Quotes[1].Offer, pricing.Gone(gone, result.Quotes[1].Offer.CheckedAt))
	for _, item := range result.Quotes {
		verified, err := testSigner.Verify(item.Token)
		if err != nil {
			t.Fatal(err)
		}
		sameQuote(t, verified, item.Offer)
	}
}

func TestQuoteRejectsMismatchedPrevious(t *testing.T) {
	fake := &fakeSource{products: map[int64]shop.Listing{7: {Ref: dkRef(7)}}}
	mux := pricesMux(fake)
	other := pricing.NewSigner(strings.Repeat("y", 32))
	for name, previous := range map[string]string{
		"other product": testSigner.Sign(builder.Offer{Shop: "digikala", ListingID: "8", PriceTomans: tomans(1)}),
		"other key":     other.Sign(builder.Offer{Shop: "digikala", ListingID: "7", PriceTomans: tomans(1)}),
		"garbage":       "abc.def",
	} {
		w := priceCall(mux, "POST", "/api/prices/quote", `{"items":[{"ref":"digikala:7"},{"ref":"digikala:7","previous":"`+previous+`"}]}`, "")
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_quote") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if len(fake.requested) != 0 {
		t.Fatalf("source called despite an invalid previous token: %v", fake.requested)
	}
	for _, body := range []string{`{"items":[]}`, `{"items":[{"ref":"digikala:"}]}`, `{"items":[` + strings.Repeat(`{"ref":"digikala:7"},`, 10) + `{"ref":"digikala:7"}]}`} {
		if w := priceCall(mux, "POST", "/api/prices/quote", body, ""); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "/api/prices/quote", strings.NewReader(`{"items":[{"ref":"digikala:7"}]}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	expectError(t, w, 403, "invalid_origin")
}

func TestPricesDisabled(t *testing.T) {
	mux := pricesMux(nil)
	expectError(t, priceCall(mux, "GET", searchPath("ryzen"), "", ""), 503, "shops_disabled")
	expectError(t, priceCall(mux, "POST", "/api/prices/quote", `{"items":[{"ref":"digikala:7"}]}`, ""), 503, "shops_disabled")
}

func TestPricesRateLimited(t *testing.T) {
	mux := pricesMux(&fakeSource{})
	for i := range 30 {
		if w := priceCall(mux, "GET", searchPath("ryzen"), "", "10.0.0.1:1000"); w.Code != 200 {
			t.Fatalf("search %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := priceCall(mux, "GET", searchPath("ryzen"), "", "10.0.0.1:2000")
	expectError(t, w, 429, "rate_limited")
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After")
	}
	if w := priceCall(mux, "GET", searchPath("ryzen"), "", "10.0.0.2:1000"); w.Code != 200 {
		t.Fatalf("other IP: %d %s", w.Code, w.Body)
	}
	for i := range 20 {
		if w := priceCall(mux, "POST", "/api/prices/quote", `{"items":[{"ref":"digikala:7"}]}`, "10.0.0.3:1"); w.Code != 200 {
			t.Fatalf("quote %d: %d %s", i, w.Code, w.Body)
		}
	}
	expectError(t, priceCall(mux, "POST", "/api/prices/quote", `{"items":[{"ref":"digikala:7"}]}`, "10.0.0.3:1"), 429, "rate_limited")
}

func TestLimiterResetsAfterWindow(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	l := newLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	if !l.allow("a") || !l.allow("a") || l.allow("a") || !l.allow("b") {
		t.Fatal("limit not applied per key")
	}
	now = now.Add(time.Minute)
	if !l.allow("a") {
		t.Fatal("window did not reset")
	}
	if _, kept := l.windows["b"]; kept {
		t.Fatal("stale key was not pruned")
	}
}

func TestPricesUnavailable(t *testing.T) {
	fake := &fakeSource{searchErr: shop.ErrUnavailable}
	expectError(t, priceCall(pricesMux(fake), "GET", searchPath("ryzen"), "", ""), 502, "shop_unavailable")
}

// knownParts is a store in which listings 7 and 70 are one part.
type knownParts struct{ refreshed []shop.Listing }

func (*knownParts) ObserveProducts(context.Context, builder.Category, string, []shop.Listing) error {
	return nil
}
func (k *knownParts) RefreshKnownProducts(_ context.Context, l []shop.Listing) error {
	k.refreshed = append(k.refreshed, l...)
	return nil
}
func (*knownParts) PartIDs(_ context.Context, refs []shop.Ref) (map[shop.Ref]int64, error) {
	out := map[shop.Ref]int64{}
	for _, r := range refs {
		out[r] = 349
	}
	return out, nil
}
func (*knownParts) PartOffers(context.Context, shop.Ref) ([]builder.Offer, error) {
	return []builder.Offer{{Shop: "digikala", ListingID: "70", Title: "Hiwa Plus", URL: "https://dk/70"}, {Shop: "technolife", ListingID: "7"}}, nil
}

// Production, 2026-12-13: a search for cases returned the Hiwa Plus from
// Technolife only and hid Digikala's lower price, though both were one part.
func TestSearchShowsTheShopsKnownToSellAPart(t *testing.T) {
	fake := &fakeSource{
		results:  []shop.Listing{{Ref: shop.Ref{Shop: "technolife", ID: "7"}, Title: "Hiwa Plus", PriceTomans: tomans(6_550_000), InStock: true}},
		products: map[int64]shop.Listing{70: {Ref: dkRef(70), Title: "Hiwa Plus", PriceTomans: tomans(6_520_000), InStock: true}},
	}
	mux := http.NewServeMux()
	RegisterPrices(mux, fake, testSigner, testOrigin, &knownParts{})
	w := priceCall(mux, "GET", searchPath("case"), "", "")
	var body struct{ Parts []partResult }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Parts) != 1 || len(body.Parts[0].Offers) != 2 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
	if o := body.Parts[0].Offers; o[0].Shop != "digikala" || *o[0].PriceTomans != 6_520_000 || o[0].URL != "https://dk/70" || o[1].Shop != "technolife" {
		t.Fatalf("offers %+v", o)
	}
}

type undecided struct{ later int }

func (*undecided) Filter(_ context.Context, _ builder.Category, l []shop.Listing) (kept, unchecked []shop.Listing) {
	return l, nil
}
func (*undecided) Decide(context.Context, builder.Category, []shop.Listing) bool { return false }
func (*undecided) Fill(context.Context, builder.Category, []shop.Listing, int) []shop.Listing {
	return []shop.Listing{{Ref: dkRef(70), Title: "found"}}
}
func (*undecided) Enqueue(builder.Category, []shop.Listing)     {}
func (u *undecided) Later(_ builder.Category, l []shop.Listing) { u.later += len(l) }

func TestSearchComparesLaterWhatItCouldNotDecide(t *testing.T) {
	fake := &fakeSource{results: []shop.Listing{{Ref: shop.Ref{Shop: "technolife", ID: "7"}, Title: "shown"}}}
	u := &undecided{}
	mux := http.NewServeMux()
	RegisterCheckedPrices(mux, fake, testSigner, testOrigin, &knownParts{}, u, u, u)
	if w := priceCall(mux, "GET", searchPath("case")+"&category=case", "", ""); w.Code != 200 || u.later != 2 {
		t.Fatalf("status %d, %d left for later", w.Code, u.later)
	}
}

// uncheckedDigikala is a check that fails for Digikala's results.
type uncheckedDigikala struct{ undecided }

func (*uncheckedDigikala) Filter(_ context.Context, _ builder.Category, l []shop.Listing) (kept, unchecked []shop.Listing) {
	return l[:1], l[1:]
}

func TestSearchShowsAnOfferFoundTwiceOnce(t *testing.T) {
	fake := &fakeSource{results: []shop.Listing{{Ref: shop.Ref{Shop: "technolife", ID: "7"}, Title: "shown"}, {Ref: dkRef(70), Title: "found"}}}
	u := &uncheckedDigikala{}
	mux := http.NewServeMux()
	RegisterCheckedPrices(mux, fake, testSigner, testOrigin, &knownParts{}, u, u, u)
	w := priceCall(mux, "GET", searchPath("case")+"&category=case", "", "")
	var body struct{ Parts []partResult }
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Parts) != 1 || len(body.Parts[0].Offers) != 2 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
}

// noChecks is a check whose model cannot be asked.
type noChecks struct {
	undecided
	filled []shop.Listing
}

func (*noChecks) Filter(_ context.Context, _ builder.Category, l []shop.Listing) (kept, unchecked []shop.Listing) {
	return nil, l
}
func (n *noChecks) Fill(_ context.Context, _ builder.Category, l []shop.Listing, _ int) []shop.Listing {
	n.filled = l
	return nil
}

// Production, 2026-12-16: with the relay refusing every call, no result was
// looked up in the other shop.
func TestSearchComparesShopsWhileTheCheckIsDown(t *testing.T) {
	fake := &fakeSource{results: []shop.Listing{
		{Ref: shop.Ref{Shop: "technolife", ID: "10707"}, Title: "کیس کامپیوتر گرین مدل ORAMAN PLUS"},
		{Ref: shop.Ref{Shop: "technolife", ID: "8"}, Title: "کاور کیس اپل ایرپاد گرین مدل X10"},
	}}
	n := &noChecks{}
	mux := http.NewServeMux()
	RegisterCheckedPrices(mux, fake, testSigner, testOrigin, &knownParts{}, n, n, n)
	if w := priceCall(mux, "GET", searchPath("case")+"&category=case", "", ""); w.Code != 200 || len(n.filled) != 1 || n.filled[0].Ref.ID != "10707" {
		t.Fatalf("status %d, filled %+v", w.Code, n.filled)
	}
}

// overlapping is a check that answers only once the other shops are being
// searched, and a fill that records what it was given.
type overlapping struct {
	undecided
	mu       sync.Mutex
	filling  chan struct{}
	once     sync.Once
	reject   bool // the check drops every result
	filled   [][]shop.Listing
	overlaps bool
	found    shop.Listing
}

func (o *overlapping) Filter(_ context.Context, _ builder.Category, l []shop.Listing) (kept, unchecked []shop.Listing) {
	select {
	case <-o.filling:
		o.overlaps = true
	case <-time.After(2 * time.Second):
	}
	if o.reject {
		return nil, nil
	}
	return l, nil
}

func (o *overlapping) Fill(_ context.Context, _ builder.Category, l []shop.Listing, _ int) []shop.Listing {
	o.mu.Lock()
	o.filled = append(o.filled, l)
	o.mu.Unlock()
	o.once.Do(func() { close(o.filling) })
	return []shop.Listing{o.found}
}

// A first search for a part used to wait for the AI check before it searched
// the other shops for the results; a title that surely names the part is now
// looked up while the AI checks it.
func TestSearchLooksUpSurePartsWhileTheCheckRuns(t *testing.T) {
	sure := shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: "10707"}, Title: "کیس کامپیوتر گرین مدل ORAMAN PLUS"}
	vague := shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: "8"}, Title: "کیس گیمینگ"}
	o := &overlapping{filling: make(chan struct{}), found: shop.Listing{Ref: dkRef(70), Title: "کیس کامپیوتر گرین ORAMAN PLUS"}}
	mux := http.NewServeMux()
	RegisterCheckedPrices(mux, &fakeSource{results: []shop.Listing{sure, vague}}, testSigner, testOrigin, &knownParts{}, o, o, o)
	w := priceCall(mux, "GET", searchPath("case")+"&category=case", "", "")
	if w.Code != 200 || !o.overlaps {
		t.Fatalf("status %d, looked up while checking: %v", w.Code, o.overlaps)
	}
	// The early lookup takes the sure title; the rest follows the check.
	if len(o.filled) != 2 || len(o.filled[0]) != 1 || o.filled[0][0].Ref != sure.Ref || len(o.filled[1]) != 1 || o.filled[1][0].Ref != vague.Ref {
		t.Fatalf("filled %+v", o.filled)
	}
	if !strings.Contains(w.Body.String(), `"listingId":"70"`) {
		t.Fatalf("found listing not shown: %s", w.Body)
	}
}

// What was found for a result the AI then drops is not shown.
func TestSearchDropsWhatWasFoundForARejectedResult(t *testing.T) {
	sure := shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: "10707"}, Title: "کیس کامپیوتر گرین مدل ORAMAN PLUS"}
	o := &overlapping{filling: make(chan struct{}), reject: true, found: shop.Listing{Ref: dkRef(70), Title: "کیس کامپیوتر گرین ORAMAN PLUS"}}
	mux := http.NewServeMux()
	RegisterCheckedPrices(mux, &fakeSource{results: []shop.Listing{sure}}, testSigner, testOrigin, &knownParts{}, o, o, o)
	w := priceCall(mux, "GET", searchPath("case")+"&category=case", "", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), `"listingId":"70"`) {
		t.Fatalf("status %d, body %s", w.Code, w.Body)
	}
}
