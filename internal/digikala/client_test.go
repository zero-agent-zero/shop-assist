package digikala

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/pricing"
)

var _ pricing.PriceSource = (*Client)(nil)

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
	var got string
	c, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		got = r.URL.Query().Get("q")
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
	if n.Load() != 1 {
		t.Errorf("requests = %d, want 1", n.Load())
	}
}

func TestSearchLimitsResults(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`{"data":{"products":[`)
	for i := 1; i <= 20; i++ {
		if i > 1 {
			sb.WriteString(",")
		}
		sb.WriteString(`{"id":` + string(rune('0'+i%10)) + `,"title_en":"x","status":"marketable"}`)
	}
	sb.WriteString(`]}}`)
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
	for _, p := range ps {
		if p.PriceTomans != nil {
			return
		}
	}
	t.Fatalf("no priced product among %d", len(ps))
}
