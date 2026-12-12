package digikala

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"shop-assist/internal/shop"
)

func TestBrandsFromCategoryFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("categories[0]"); got != "6888" {
			t.Errorf("category %q", got)
		}
		w.Write([]byte(`{"data":{"widgets":[{"type":"vertical_product_listing","data":{"widgets":[
			{"type":"product","data":{"id":1}},
			{"type":"filter","data":{"filters":{"brands":{"options":[{"title_en":"ASUS","title_fa":"ایسوس"}]}}}}]}}]}}`))
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Brands(context.Background(), shop.PartMotherboard)
	if want := []shop.Brand{{Name: "ASUS", NameFa: "ایسوس"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
}
