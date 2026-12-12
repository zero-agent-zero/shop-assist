package interview

import (
	"context"
	"testing"

	"shop-assist/internal/shop"
)

func TestListedBrandsAreKnown(t *testing.T) {
	for _, c := range []struct{ group, en, fa, want string }{
		{groupBoard, "GIGABYTE", "گیگابایت", "gigabyte"},
		{groupMemory, "HPE", "اچ پی ای", "hpe"},
		{groupMemory, "HP", "اچ‌ پی", "hp"},
		{groupMemory, "SK hynix", "اس کی هاینیکس", "skhynix"},
		{groupSSD, "GIGABYTE AORUS", "گیگابایت آروس", "gigabyte"},
		{groupHDD, "Hitachi", "هیتاچی", "hgst"},
	} {
		if got, _ := listedBrand(c.group, shop.Brand{Name: c.en, NameFa: c.fa}); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.group, c.en, got, c.want)
		}
	}
	if got := brandOf(groupSSD, titleText(shop.Listing{Title: "اس اس دی لکسار 512 گیگابایت"})); got != "lexar" {
		t.Errorf("size unit read as a brand: %q", got)
	}
}

type listingShops struct{ Shops }

func (listingShops) Brands(_ context.Context, part string) ([]shop.Brand, []string) {
	if part != shop.PartMemory {
		return nil, nil
	}
	return []shop.Brand{{Name: "Geil"}, {Name: "Miscellaneous"}}, nil
}

func TestChoicesAddShopFilterBrands(t *testing.T) {
	r, _ := sizedRig(t)
	s := r.suggester()
	s.o.Shops = listingShops{s.o.Shops}
	got, err := s.Choices(context.Background(), "gaming", "1440p")
	if err != nil {
		t.Fatal(err)
	}
	brands := got.Groups[groupMemory].Brands
	if len(brands) < 2 || brands[len(brands)-1].ID != "geil" || brands[len(brands)-1].NameFa != "گیل" {
		t.Fatalf("filter brand missing after the sold ones: %+v", brands)
	}
}
