package digikala

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/pricing"
)

var (
	_ pricing.PriceSource = (*Client)(nil)
	_ pricing.SpecSource  = (*Client)(nil)
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newClient(t *testing.T, h http.HandlerFunc, o Options) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	o.BaseURL = srv.URL
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func serve(b []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	}
}

func TestSearchMapsProductsAndConvertsRials(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "search.json")), Options{})
	ps, err := c.Search(context.Background(), "ryzen 5 7600")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 {
		t.Fatalf("got %d products", len(ps))
	}
	p := ps[0]
	if p.ID != 12345678 || !strings.Contains(p.Title, "Ryzen 5 7600") {
		t.Errorf("bad product %+v", p)
	}
	if p.URL != "https://www.digikala.com/product/dkp-12345678/" {
		t.Errorf("url %q", p.URL)
	}
	if !strings.HasSuffix(p.Image, "ryzen-5-7600.jpg") {
		t.Errorf("image %q", p.Image)
	}
	if p.PriceTomans == nil || *p.PriceTomans != 10500000 || !p.InStock {
		t.Errorf("price/stock %+v", p)
	}
	q := ps[1]
	if q.Title != "AMD Ryzen 5 7600X Processor" || q.URL != "https://www.digikala.com/product/dkp-12345679/" {
		t.Errorf("fallback/absolute url %+v", q)
	}
	if q.PriceTomans != nil || q.InStock {
		t.Errorf("unsellable should have nil price: %+v", q)
	}
}

func TestSearchSendsQueryAndCaches(t *testing.T) {
	var n atomic.Int32
	var got, path string
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		got = r.URL.Query().Get("q")
		path = r.URL.Path
		serve(fixture(t, "search.json"))(w, r)
	}, Options{})
	for i := 0; i < 2; i++ {
		if _, err := c.Search(context.Background(), "ryzen 5 7600"); err != nil {
			t.Fatal(err)
		}
	}
	if got != "ryzen 5 7600" {
		t.Errorf("q = %q", got)
	}
	if path != "/discovery/api/v2/search" {
		t.Errorf("path = %q", path)
	}
	if n.Load() != 1 {
		t.Errorf("requests = %d, want 1", n.Load())
	}
}

func TestSearchLimitsResults(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"data":{"widgets":[{"type":"vertical_product_listing","data":{"widgets":[`)
	for i := 1; i <= 20; i++ {
		if i > 1 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"type":"product","data":{"id":` + strconv.Itoa(i) + `,"title_en":"x","status":"marketable"}}`)
	}
	sb.WriteString(`]}}]}}`)
	c, _ := newClient(t, serve([]byte(sb.String())), Options{})
	ps, err := c.Search(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 12 {
		t.Errorf("got %d", len(ps))
	}
}

func TestProductMaps(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "product.json")), Options{})
	p, err := c.Product(context.Background(), 12345678)
	if err != nil {
		t.Fatal(err)
	}
	if p.PriceTomans == nil || *p.PriceTomans != 10500000 || !p.InStock {
		t.Errorf("%+v", p)
	}
}

func TestProductWithoutPriceIsUnavailable(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "product_out_of_stock.json")), Options{})
	p, err := c.Product(context.Background(), 12345679)
	if err != nil {
		t.Fatal(err)
	}
	if p.PriceTomans != nil || p.InStock {
		t.Errorf("%+v", p)
	}
	if p.ID != 12345679 {
		t.Errorf("id %d", p.ID)
	}
}

func TestZeroPriceIsNil(t *testing.T) {
	body := `{"data":{"product":{"id":5,"title_en":"x","status":"marketable","default_variant":{"price":{"selling_price":0}}}}}`
	c, _ := newClient(t, serve([]byte(body)), Options{})
	p, err := c.Product(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if p.PriceTomans != nil || p.InStock {
		t.Errorf("%+v", p)
	}
}

func TestProductNotFound(t *testing.T) {
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, Options{})
	_, err := c.Product(context.Background(), 1)
	if !errors.Is(err, pricing.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestFailuresAreUnavailable(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"403":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) },
		"500":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
		"json": func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) },
		"timeout": func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(300 * time.Millisecond)
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			c, _ := newClient(t, h, Options{Timeout: 100 * time.Millisecond})
			if _, err := c.Search(context.Background(), "x"); !errors.Is(err, pricing.ErrUnavailable) {
				t.Errorf("search err = %v", err)
			}
			if _, err := c.Product(context.Background(), 1); !errors.Is(err, pricing.ErrUnavailable) {
				t.Errorf("product err = %v", err)
			}
		})
	}
}

func TestErrorsAreNotCached(t *testing.T) {
	var n atomic.Int32
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.WriteHeader(500)
			return
		}
		serve(fixture(t, "search.json"))(w, r)
	}, Options{})
	if _, err := c.Search(context.Background(), "a"); err == nil {
		t.Fatal("want error")
	}
	if _, err := c.Search(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
}

func TestNewRejectsBadProxy(t *testing.T) {
	if _, err := New(Options{BaseURL: "https://api.digikala.com", ProxyURL: "ftp://x"}); err == nil {
		t.Error("want error")
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("DIGIKALA_LIVE") != "1" {
		t.Skip("set DIGIKALA_LIVE=1")
	}
	c, err := New(Options{BaseURL: "https://api.digikala.com"})
	if err != nil {
		t.Fatal(err)
	}
	ps, err := c.Search(context.Background(), "ryzen")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) > 0 {
		sp, err := c.Specs(context.Background(), ps[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(sp.Rows) == 0 {
			t.Fatalf("specs for %d have no rows", ps[0].ID)
		}
		t.Logf("specs for %d: %d rows", ps[0].ID, len(sp.Rows))
	}
	for _, p := range ps {
		if p.PriceTomans != nil {
			return
		}
	}
	t.Fatalf("no priced product among %d", len(ps))
}

func TestSpecsReadsSpecificationTable(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "product.json")), Options{})
	sp, err := c.Specs(context.Background(), 12345678)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sp.Title, "پردازنده") || !strings.Contains(sp.Title, "AMD Ryzen 5 7600 Processor") {
		t.Errorf("title %q", sp.Title)
	}
	if len(sp.Rows) != 4 {
		t.Fatalf("rows %+v", sp.Rows)
	}
	if want := (pricing.SpecRow{Group: "مشخصات فنی", Title: "سوکت", Value: "AM5"}); sp.Rows[0] != want {
		t.Errorf("row0 %+v", sp.Rows[0])
	}
}

func TestSpecsSharesProductFetch(t *testing.T) {
	var n atomic.Int32
	body := fixture(t, "product.json")
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Write(body)
	}, Options{})
	if _, err := c.Product(context.Background(), 12345678); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Specs(context.Background(), 12345678); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 {
		t.Errorf("server saw %d requests", n.Load())
	}
}

func TestMalformedSpecificationsStillPrice(t *testing.T) {
	cases := []struct {
		spec string
		rows int
		val  string
	}{
		{`null`, 0, ""},
		{`"oops"`, 0, ""},
		{`{"a":1}`, 0, ""},
		{`[{"title":"g","attributes":[{"title":"x","values":[1, {"y":2}, "ok"]}]}]`, 1, "1, ok"},
	}
	for _, tc := range cases {
		body := fmt.Sprintf(`{"data":{"product":{"id":7,"title_fa":"a","status":"marketable","default_variant":{"price":{"selling_price":50000}},"specifications":%s}}}`, tc.spec)
		c, _ := newClient(t, serve([]byte(body)), Options{})
		p, err := c.Product(context.Background(), 7)
		if err != nil || p.PriceTomans == nil || *p.PriceTomans != 5000 {
			t.Fatalf("%s: product %+v err %v", tc.spec, p, err)
		}
		sp, err := c.Specs(context.Background(), 7)
		if err != nil {
			t.Fatalf("%s: specs err %v", tc.spec, err)
		}
		if len(sp.Rows) != tc.rows || (tc.rows == 1 && sp.Rows[0].Value != tc.val) {
			t.Errorf("%s: rows %+v", tc.spec, sp.Rows)
		}
	}

	// One bad group or attribute must not discard the rest of the table.
	mixed := `[
		"not a group",
		{"title":"bad","attributes":"oops"},
		{"title":"g1","attributes":[
			{"title":"سوکت","values":"AM5"},
			{"title":"bad","values":{"x":1}},
			7,
			{"title":["bad"],"values":["x"]},
			{"title":"هسته","values":[6]}
		]},
		{"title":["bad"],"attributes":[]},
		{"title":"g2","attributes":[{"title":"حافظه","values":["DDR5"]}]}
	]`
	body := fmt.Sprintf(`{"data":{"product":{"id":7,"title_fa":"a","status":"marketable","default_variant":{"price":{"selling_price":50000}},"specifications":%s}}}`, mixed)
	c, _ := newClient(t, serve([]byte(body)), Options{})
	sp, err := c.Specs(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	want := []pricing.SpecRow{
		{Group: "g1", Title: "سوکت", Value: "AM5"},
		{Group: "g1", Title: "هسته", Value: "6"},
		{Group: "g2", Title: "حافظه", Value: "DDR5"},
	}
	if !reflect.DeepEqual(sp.Rows, want) {
		t.Errorf("mixed rows = %+v, want %+v", sp.Rows, want)
	}
}

func TestSpecsCacheIsNotShared(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "product.json")), Options{})
	sp, err := c.Specs(context.Background(), 12345678)
	if err != nil {
		t.Fatal(err)
	}
	want := sp.Rows[0]
	sp.Rows[0].Value = "changed"
	again, err := c.Specs(context.Background(), 12345678)
	if err != nil {
		t.Fatal(err)
	}
	if again.Rows[0] != want {
		t.Errorf("cached row changed to %+v", again.Rows[0])
	}
}

func TestSpecsWithoutTableIsTitleOnly(t *testing.T) {
	c, _ := newClient(t, serve(fixture(t, "product_out_of_stock.json")), Options{})
	sp, err := c.Specs(context.Background(), 12345679)
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Rows) != 0 || sp.Title == "" {
		t.Errorf("%+v", sp)
	}
}

func TestSpecsNotFound(t *testing.T) {
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, Options{})
	_, err := c.Specs(context.Background(), 1)
	if !errors.Is(err, pricing.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestSpecsAreCapped(t *testing.T) {
	var attrs []string
	for i := 0; i < 100; i++ {
		attrs = append(attrs, fmt.Sprintf(`{"title":"t%d","values":["%s"]}`, i, strings.Repeat("ب", 400)))
	}
	body := fmt.Sprintf(`{"data":{"product":{"id":7,"title_fa":"a","specifications":[{"title":"g","attributes":[%s]}]}}}`, strings.Join(attrs, ","))
	c, _ := newClient(t, serve([]byte(body)), Options{})
	sp, err := c.Specs(context.Background(), 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(sp.Rows) != 80 || len([]rune(sp.Rows[0].Value)) != 300 {
		t.Errorf("rows %d, value runes %d", len(sp.Rows), len([]rune(sp.Rows[0].Value)))
	}
}

func TestTooManyRequestsIsRetriedOnce(t *testing.T) {
	body := fixture(t, "product.json")
	var hits atomic.Int32
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		serve(body)(w, r)
	}, Options{})
	p, err := c.Product(context.Background(), 12345678)
	if err != nil || p.PriceTomans == nil || hits.Load() != 2 {
		t.Fatalf("product %+v err %v hits %d", p, err, hits.Load())
	}
}

func TestTooManyRequestsTwiceFails(t *testing.T) {
	var hits atomic.Int32
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}, Options{})
	c.retryWait = time.Millisecond
	_, err := c.Product(context.Background(), 12345678)
	if !errors.Is(err, pricing.ErrUnavailable) || hits.Load() != 2 {
		t.Fatalf("err %v hits %d", err, hits.Load())
	}
}

func TestRequestsInFlightAreBounded(t *testing.T) {
	body := fixture(t, "product.json")
	var now, peak atomic.Int32
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := now.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		serve(body)(w, r)
	}, Options{CacheTTL: time.Nanosecond})
	done := make(chan error, 12)
	for i := range 12 {
		go func() {
			_, err := c.Specs(context.Background(), int64(1000+i))
			done <- err
		}()
	}
	for range 12 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if peak.Load() > maxInFlight || peak.Load() < 2 {
		t.Fatalf("peak in flight %d, want 2..%d", peak.Load(), maxInFlight)
	}
}

func TestRetryAfterIsCapped(t *testing.T) {
	c := &Client{retryWait: 700 * time.Millisecond}
	for header, want := range map[string]time.Duration{
		"": 700 * time.Millisecond, "x": 700 * time.Millisecond, "0": 100 * time.Millisecond,
		"1": time.Second, "60": maxRetryWait,
	} {
		if got := c.retryAfter(header); got != want {
			t.Errorf("Retry-After %q: %v, want %v", header, got, want)
		}
	}
}
