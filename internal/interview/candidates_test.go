package interview

import (
	"context"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

func TestGroupPartsMergesShopsAndTakesCheapest(t *testing.T) {
	price := func(v int64) *int64 { return &v }
	list := []shop.Listing{
		{Ref: shop.Ref{Shop: "digikala", ID: "1"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB", TitleEn: "MSI GeForce RTX 4060 Ti GAMING X SLIM 16G", PriceTomans: price(5_000_000), InStock: true},
		{Ref: shop.Ref{Shop: "technolife", ID: "a"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB", TitleEn: "MSI GeForce RTX 4060 Ti GAMING X SLIM 16G", PriceTomans: price(4_500_000), InStock: true},
		{Ref: shop.Ref{Shop: "digikala", ID: "2"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 8GB", TitleEn: "MSI GeForce RTX 4060 Ti GAMING X SLIM 8G", PriceTomans: price(3_000_000), InStock: true},
	}
	groups := (&Suggester{}).groupParts(context.Background(), builder.Graphics, list)
	if len(groups) != 2 || len(groups[0].offers) != 1 || len(groups[1].offers) != 2 {
		t.Fatalf("groups: %+v", groups)
	}
	if got := groups[1].offers[0].Ref; got.Shop != "technolife" || groups[1].id != "p:technolife:a" {
		t.Fatalf("cheapest offer %v id %s", got, groups[1].id)
	}
}
