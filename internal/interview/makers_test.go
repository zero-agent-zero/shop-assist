package interview

import (
	"context"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

func TestGraphicsMakerBesideChip(t *testing.T) {
	needs := Needs{GPUBrand: "nvidia", GPUMaker: "asus"}
	asus := "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 8 گیگابایت"
	if !matchesSlot(needs, builder.Graphics, asus) {
		t.Fatal("an ASUS GeForce card was refused")
	}
	if matchesSlot(needs, builder.Graphics, "کارت گرافیک ام اس آی GeForce RTX 4060 8 گیگابایت") {
		t.Fatal("another maker's card passed")
	}
	needs.GPUMaker = "gigabyte"
	if matchesSlot(needs, builder.Graphics, asus) {
		t.Fatal("the size unit read as Gigabyte")
	}
	if got, want := slotQuery(Needs{GPUBrand: "nvidia", GPUMaker: "asus"}, builder.Graphics, "کارت گرافیک"), "کارت گرافیک انویدیا ایسوس"; got != want {
		t.Fatalf("query %q, want %q", got, want)
	}
}

type makerShops struct{ Shops }

func (makerShops) Brands(_ context.Context, part string) ([]shop.Brand, []string) {
	switch part {
	case shop.PartCooler:
		return []shop.Brand{{Name: "Intel"}, {Name: "DeepCool"}}, nil
	case shop.PartGraphics:
		return []shop.Brand{{Name: "AMD"}, {Name: "ZOTAC"}}, nil
	}
	return nil, nil
}

func TestChoicesListMakersWithoutSearching(t *testing.T) {
	r, _ := sizedRig(t)
	s := r.suggester()
	s.o.Shops = makerShops{s.o.Shops}
	got, err := s.Choices(context.Background(), "gaming", "1440p")
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Groups[groupCooler].Brands; len(b) != 2 || b[0].ID != "deepcool" || b[1].ID != "intel" {
		t.Fatalf("coolers: %+v", b)
	}
	if b := got.Groups[groupGraphics].Brands; len(b) != 1 || b[0].ID != "zotac" {
		t.Fatalf("graphics makers: %+v", b)
	}
	if len(r.prices.queries) != 4 {
		t.Fatalf("searched %q", r.prices.queries)
	}
}
