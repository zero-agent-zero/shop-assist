package interview

import (
	"testing"
	"time"

	"shop-assist/internal/shop"
)

func TestOtherShopsKeepsEachOtherShopsCheapestOffer(t *testing.T) {
	listing := func(code, id string, price int64) shop.Listing {
		return shop.Listing{Ref: shop.Ref{Shop: code, ID: id}, Title: id, InStock: true, PriceTomans: &price}
	}
	offers := []shop.Listing{listing("digikala", "1", 10), listing("digikala", "2", 11), listing("technolife", "3", 12), listing("technolife", "4", 13)}
	got := otherShops(candidate{product: offers[0], offers: offers}, time.Now())
	if len(got) != 1 || got[0].Shop != "technolife" || got[0].ListingID != "3" || *got[0].PriceTomans != 12 {
		t.Fatalf("otherShops = %+v", got)
	}
}
