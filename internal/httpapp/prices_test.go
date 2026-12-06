package httpapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

const testOrigin = "https://shop.example"

var testSigner = pricing.NewSigner(strings.Repeat("x", 32))

type fakeSource struct {
	mu        sync.Mutex
	queries   []string
	searchErr error
	results   []pricing.Product
	products  map[int64]pricing.Product
	errs      map[int64]error
	requested []int64
}

func (f *fakeSource) Search(_ context.Context, query string) ([]pricing.Product, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, query)
	return f.results, f.searchErr
}

func (f *fakeSource) Product(_ context.Context, id int64) (pricing.Product, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requested = append(f.requested, id)
	if err := f.errs[id]; err != nil {
		return pricing.Product{}, err
	}
	return f.products[id], nil
}

func tomans(v int64) *int64 { return &v }

func pricesMux(source pricing.PriceSource) *http.ServeMux {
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
	return "/api/prices/digikala/search?" + url.Values{"q": {q}}.Encode()
}

func expectError(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || !strings.Contains(w.Body.String(), `"error":"`+code+`"`) {
		t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, status, code)
	}
}

// sameQuote compares quotes by their JSON form, which is what clients see.
func sameQuote(t *testing.T, got, want builder.DigikalaQuote) {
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
	expectError(t, priceCall(mux, "GET", "/api/prices/digikala/search", "", ""), 400, "invalid_query")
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
	if strings.TrimSpace(w.Body.String()) != `{"products":[]}` {
		t.Fatalf("empty result: %s", w.Body)
	}
	priceCall(mux, "GET", searchPath("٣٢ گیگ "+strings.Repeat("a", 90)), "", "")
	if got := fake.queries[1]; got != "32 گیگ "+strings.Repeat("a", 90) {
		t.Fatalf("arabic digits: %q", got)
	}
}

func TestSearchReturnsSignedQuotes(t *testing.T) {
	fake := &fakeSource{results: []pricing.Product{
		{ID: 7, Title: "Ryzen 5 7600", URL: "https://www.digikala.com/product/dkp-7/", Image: "https://dkstatics-public.digikala.com/7.jpg", PriceTomans: tomans(9_000_000), InStock: true},
		{ID: 8, Title: "Old board"},
	}}
	before := time.Now().Add(-time.Second)
	w := priceCall(pricesMux(fake), "GET", searchPath("ryzen"), "", "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var body struct {
		Products []signedQuote `json:"products"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Products) != 2 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
	for i, item := range body.Products {
		verified, err := testSigner.Verify(item.Token)
		if err != nil {
			t.Fatalf("product %d token: %v", i, err)
		}
		sameQuote(t, verified, item.Quote)
		sameQuote(t, item.Quote, pricing.Refresh(nil, fake.results[i], item.Quote.CheckedAt))
		if item.Quote.CheckedAt.Before(before) {
			t.Fatalf("checkedAt %v", item.Quote.CheckedAt)
		}
	}
	if q := body.Products[1].Quote; q.PriceTomans != nil || q.InStock {
		t.Fatalf("unpriced product became priced: %+v", q)
	}
}

func TestQuoteRefreshesWithPrevious(t *testing.T) {
	fetched := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	previous := builder.DigikalaQuote{ProductID: 7, Title: "Ryzen", URL: "https://www.digikala.com/product/dkp-7/", PriceTomans: tomans(9_500_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched}
	fake := &fakeSource{products: map[int64]pricing.Product{7: {ID: 7, Title: "Ryzen 5"}}}
	w := priceCall(pricesMux(fake), "POST", "/api/prices/digikala/quote", `{"items":[{"productId":7,"previous":"`+testSigner.Sign(previous)+`"}]}`, "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var body struct {
		Quotes []signedQuote `json:"quotes"`
		Failed []int64       `json:"failed"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || len(body.Quotes) != 1 || body.Failed == nil || len(body.Failed) != 0 {
		t.Fatalf("body %s, %v", w.Body, err)
	}
	q := body.Quotes[0].Quote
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
	gone := builder.DigikalaQuote{ProductID: 9, Title: "Gone", PriceTomans: tomans(4_000_000), FetchedAt: fetched, InStock: true, CheckedAt: fetched}
	fake := &fakeSource{
		products: map[int64]pricing.Product{7: {ID: 7, Title: "OK", PriceTomans: tomans(1_000), InStock: true}},
		errs:     map[int64]error{8: pricing.ErrUnavailable, 9: pricing.ErrNotFound, 10: pricing.ErrNotFound},
	}
	body := `{"items":[{"productId":7},{"productId":8},{"productId":9,"previous":"` + testSigner.Sign(gone) + `"},{"productId":10}]}`
	w := priceCall(pricesMux(fake), "POST", "/api/prices/digikala/quote", body, "")
	if w.Code != 200 {
		t.Fatalf("status %d %s", w.Code, w.Body)
	}
	var result struct {
		Quotes []signedQuote `json:"quotes"`
		Failed []int64       `json:"failed"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Quotes) != 2 || !reflect.DeepEqual(result.Failed, []int64{8, 10}) {
		t.Fatalf("result %s", w.Body)
	}
	ok := result.Quotes[0].Quote
	if ok.ProductID != 7 || ok.PriceTomans == nil || *ok.PriceTomans != 1_000 || !ok.InStock {
		t.Fatalf("product 7: %+v", ok)
	}
	sameQuote(t, result.Quotes[1].Quote, pricing.Gone(gone, result.Quotes[1].Quote.CheckedAt))
	for _, item := range result.Quotes {
		verified, err := testSigner.Verify(item.Token)
		if err != nil {
			t.Fatal(err)
		}
		sameQuote(t, verified, item.Quote)
	}
}

func TestQuoteRejectsMismatchedPrevious(t *testing.T) {
	fake := &fakeSource{products: map[int64]pricing.Product{7: {ID: 7}}}
	mux := pricesMux(fake)
	other := pricing.NewSigner(strings.Repeat("y", 32))
	for name, previous := range map[string]string{
		"other product": testSigner.Sign(builder.DigikalaQuote{ProductID: 8, PriceTomans: tomans(1)}),
		"other key":     other.Sign(builder.DigikalaQuote{ProductID: 7, PriceTomans: tomans(1)}),
		"garbage":       "abc.def",
	} {
		w := priceCall(mux, "POST", "/api/prices/digikala/quote", `{"items":[{"productId":7},{"productId":7,"previous":"`+previous+`"}]}`, "")
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_quote") {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	if len(fake.requested) != 0 {
		t.Fatalf("source called despite an invalid previous token: %v", fake.requested)
	}
	for _, body := range []string{`{"items":[]}`, `{"items":[{"productId":0}]}`, `{"items":[` + strings.Repeat(`{"productId":7},`, 10) + `{"productId":7}]}`} {
		if w := priceCall(mux, "POST", "/api/prices/digikala/quote", body, ""); w.Code != 400 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "/api/prices/digikala/quote", strings.NewReader(`{"items":[{"productId":7}]}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	expectError(t, w, 403, "invalid_origin")
}

func TestPricesDisabled(t *testing.T) {
	mux := pricesMux(nil)
	w := priceCall(mux, "GET", "/api/features", "", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"digikala":false}` {
		t.Fatalf("features: %d %s", w.Code, w.Body)
	}
	expectError(t, priceCall(mux, "GET", searchPath("ryzen"), "", ""), 503, "digikala_disabled")
	expectError(t, priceCall(mux, "POST", "/api/prices/digikala/quote", `{"items":[{"productId":7}]}`, ""), 503, "digikala_disabled")

	w = priceCall(pricesMux(&fakeSource{}), "GET", "/api/features", "", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"digikala":true}` {
		t.Fatalf("features enabled: %d %s", w.Code, w.Body)
	}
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
		if w := priceCall(mux, "POST", "/api/prices/digikala/quote", `{"items":[{"productId":7}]}`, "10.0.0.3:1"); w.Code != 200 {
			t.Fatalf("quote %d: %d %s", i, w.Code, w.Body)
		}
	}
	expectError(t, priceCall(mux, "POST", "/api/prices/digikala/quote", `{"items":[{"productId":7}]}`, "10.0.0.3:1"), 429, "rate_limited")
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
	fake := &fakeSource{searchErr: pricing.ErrUnavailable}
	expectError(t, priceCall(pricesMux(fake), "GET", searchPath("ryzen"), "", ""), 502, "digikala_unavailable")
}
