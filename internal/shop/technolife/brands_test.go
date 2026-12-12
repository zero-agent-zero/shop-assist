package technolife

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"shop-assist/internal/shop"
)

func TestBrandsFromCategoryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/category/pc-equipment/pc-part/pc-ram" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"dehydratedState":{"queries":[
			{"queryKey":["content",{"query":{"__name":"get_menu_filters"}}],"state":{"data":{"page_filters":[
				{"title":"برندها","items":[{"name":"کینگستون (13)","enName":"Kingston"}]}]}}}]}}}}</script>`))
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Brands(context.Background(), shop.PartMemory)
	if want := []shop.Brand{{Name: "Kingston", NameFa: "کینگستون"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}
