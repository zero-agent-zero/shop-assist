package technolife

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"shop-assist/internal/shop"
)

// serve answers like the shop: the trimmed page data inside a script tag.
func serve(t *testing.T, pages map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		data := []byte(`{}`)
		if file != "" {
			var err error
			if data, err = os.ReadFile("testdata/" + file); err != nil {
				t.Error(err)
			}
		}
		w.Write([]byte(`<html><head><script id="__NEXT_DATA__" type="application/json">` + string(data) + `</script></head></html>`))
	}))
	t.Cleanup(srv.Close)
	c, err := New(Options{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSearchParsesListings(t *testing.T) {
	c := serve(t, map[string]string{"/product/list/search": "search.json"})
	got, err := c.Search(context.Background(), "rtx 4060")
	if err != nil || len(got) != 6 {
		t.Fatalf("%d listings, %v", len(got), err)
	}
	first := got[0]
	if first.Ref != (shop.Ref{Shop: "technolife", ID: "111200"}) || !first.InStock || *first.PriceTomans != 815_999_000 {
		t.Fatalf("%+v", first)
	}
	if first.URL != c.base+"/product-111200" || !strings.HasPrefix(first.Image, c.base+"/image/small_product-TLP-111200") {
		t.Fatalf("url %q image %q", first.URL, first.Image)
	}
	if !strings.Contains(first.Title, "ROG Strix") {
		t.Fatal(first.Title)
	}
	if hosts := c.ImageHosts(); len(hosts) != 1 || !strings.HasPrefix(hosts[0], "http://127.0.0.1") {
		t.Fatal(hosts)
	}
}

func TestSearchDiscountedPriceAndUnavailable(t *testing.T) {
	if p, ok := tomans(cmpPrice(349_999_000, 353_000_000), 3000); !ok || *p != 349_999_000 {
		t.Fatal(p, ok)
	}
	if p, ok := tomans(100_000, 0); ok || p != nil {
		t.Fatal("unavailable listing priced")
	}
	if p, ok := tomans(0, 5); ok || p != nil {
		t.Fatal("free listing priced")
	}
	if id, ok := listingID("TLP-43395"); !ok || id != "43395" {
		t.Fatal(id, ok)
	}
	for _, bad := range []string{"43395", "TLP-", "TLP-x", "TLP-0"} {
		if _, ok := listingID(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestListingTakesCheapestAvailableSeller(t *testing.T) {
	c := serve(t, map[string]string{"/product-43395": "product.json"})
	l, err := c.Listing(context.Background(), "43395")
	if err != nil {
		t.Fatal(err)
	}
	// The cheaper seller has none in stock; the dearer one has no discount.
	if !l.InStock || *l.PriceTomans != 625_999_000 {
		t.Fatalf("%+v", l)
	}
	if !strings.Contains(l.TitleEn, "Asus ROG Strix") || !strings.HasPrefix(l.Image, c.base+"/image/gallery-0-TLP-43395") {
		t.Fatalf("%+v", l)
	}
}

func TestSpecsReadsConfigurationGroups(t *testing.T) {
	c := serve(t, map[string]string{"/product-43395": "product.json"})
	s, err := c.Specs(context.Background(), "43395")
	if err != nil || !strings.Contains(s.Title, " / Asus ROG") || len(s.Rows) == 0 {
		t.Fatalf("%+v %v", s, err)
	}
	var found bool
	for _, row := range s.Rows {
		if row.Group == "مشخصات فیزیکی" && row.Title == "وزن" {
			found = true
			if row.Value != "2.5 کیلوگرم" {
				t.Fatalf("value %q", row.Value)
			}
		}
	}
	if !found {
		t.Fatalf("rows %+v", s.Rows)
	}
}

func TestMissingProductAndBadIDs(t *testing.T) {
	c := serve(t, map[string]string{"/product-1": ""})
	if _, err := c.Listing(context.Background(), "1"); !errors.Is(err, shop.ErrNotFound) {
		t.Fatalf("no product query: %v", err)
	}
	if _, err := c.Listing(context.Background(), "2"); !errors.Is(err, shop.ErrNotFound) {
		t.Fatalf("404: %v", err)
	}
	if _, err := c.Listing(context.Background(), "../x"); !errors.Is(err, shop.ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}
}

// TestLive reads the real shop; run with SHOP_LIVE=1 from a network that
// reaches it.
func TestLive(t *testing.T) {
	if os.Getenv("SHOP_LIVE") == "" {
		t.Skip("set SHOP_LIVE=1")
	}
	c, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	found, err := c.Search(ctx, "rtx 4060")
	if err != nil || len(found) == 0 {
		t.Fatalf("search: %d, %v", len(found), err)
	}
	l, err := c.Listing(ctx, found[0].Ref.ID)
	if err != nil || l.Title == "" {
		t.Fatalf("listing: %+v, %v", l, err)
	}
	s, err := c.Specs(ctx, found[0].Ref.ID)
	if err != nil || len(s.Rows) == 0 {
		t.Fatalf("specs: %d rows, %v", len(s.Rows), err)
	}
}

// The site's pages after the first hold their results at the top level, not
// inside a list of pages.
func TestSearchReadsLaterSitePages(t *testing.T) {
	raw, err := os.ReadFile("testdata/search.json")
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Props struct {
			PageProps struct {
				DehydratedState struct {
					Queries []struct {
						QueryKey json.RawMessage `json:"queryKey"`
						State    struct {
							Data struct {
								Pages []json.RawMessage `json:"pages"`
							} `json:"data"`
						} `json:"state"`
					} `json:"queries"`
				} `json:"dehydratedState"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	q := page.Props.PageProps.DehydratedState.Queries[0]
	var later bytes.Buffer
	later.WriteString(`{"props":{"pageProps":{"dehydratedState":{"queries":[{"queryKey":`)
	later.Write(q.QueryKey)
	later.WriteString(`,"state":{"data":`)
	later.Write(q.State.Data.Pages[0])
	later.WriteString(`}}]}}}}`)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "2" {
			t.Errorf("asked for %s", r.URL)
		}
		w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">` + later.String() + `</script>`))
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := c.SearchPage(context.Background(), "rtx 4060", 3) // our third page is the site's second
	if err != nil || len(got) != 6 {
		t.Fatalf("%d listings, %v", len(got), err)
	}
}
