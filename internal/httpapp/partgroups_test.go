package httpapp

import (
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

func TestGroupPartsMergesSameCardAndSortsOffers(t *testing.T) {
	price := func(n int64) *int64 { return &n }
	listings := []shop.Listing{
		{Ref: shop.Ref{Shop: "digikala", ID: "1"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB", PriceTomans: price(30), InStock: true},
		{Ref: shop.Ref{Shop: "digikala", ID: "2"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 8GB", PriceTomans: price(20), InStock: true},
		{Ref: shop.Ref{Shop: "technolife", ID: "9"}, Title: "کارت گرافیک MSI GeForce RTX 4060 Ti GAMING X SLIM 16GB", PriceTomans: price(28), InStock: true},
		{Ref: shop.Ref{Shop: "technolife", ID: "10"}, Title: "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB", PriceTomans: price(25)},
	}
	offers := make([]signedOffer, len(listings))
	for i, l := range listings {
		offers[i] = signedOffer{Ref: l.Ref, Offer: builder.Offer{Shop: l.Ref.Shop, ListingID: l.Ref.ID, PriceTomans: l.PriceTomans, InStock: l.InStock, CheckedAt: time.Now()}}
	}
	parts := groupParts("", listings, offers, nil, nil)
	if len(parts) != 2 {
		t.Fatalf("parts %d: %+v", len(parts), parts)
	}
	// The 8 GB card is cheapest, so it comes first; the 16 GB card has three offers.
	if len(parts[0].Offers) != 1 || *parts[0].CheapestTomans != 20 {
		t.Fatalf("first part %+v", parts[0])
	}
	big := parts[1]
	if len(big.Offers) != 3 || *big.CheapestTomans != 28 || big.Offers[0].Shop != "technolife" || big.Offers[2].InStock {
		t.Fatalf("second part %+v", big)
	}
}

func TestGroupPartsKeepsStoredPartTogether(t *testing.T) {
	listings := []shop.Listing{
		{Ref: shop.Ref{Shop: "digikala", ID: "1"}, Title: "x"},
		{Ref: shop.Ref{Shop: "technolife", ID: "2"}, Title: "y"},
	}
	offers := []signedOffer{{Ref: listings[0].Ref}, {Ref: listings[1].Ref}}
	ids := map[shop.Ref]int64{listings[0].Ref: 5, listings[1].Ref: 5}
	parts := groupParts("", listings, offers, ids, map[int64]builder.PartSummary{5: {Category: builder.CPU, Title: "stored"}})
	if len(parts) != 1 || len(parts[0].Offers) != 2 || parts[0].PartID != 5 || parts[0].Title != "stored" || parts[0].Specs == nil {
		t.Fatalf("%+v", parts)
	}
}

func TestGroupPartsJoinsAModelSplitElsewhere(t *testing.T) {
	listings := []shop.Listing{
		{Ref: shop.Ref{Shop: "digikala", ID: "21356335"}, Title: "کیس کامپیوتر گیمینگ اوست مدل AQ15 TG B"},
		{Ref: shop.Ref{Shop: "technolife", ID: "448447"}, Title: "کیس کامپیوتر اوست مدل AQ-15TG-B"},
	}
	offers := []signedOffer{{Ref: listings[0].Ref}, {Ref: listings[1].Ref}}
	ids := map[shop.Ref]int64{listings[0].Ref: 9, listings[1].Ref: 353}
	known := map[int64]builder.PartSummary{9: {}, 353: {}}
	if parts := groupParts("", listings, offers, ids, known); len(parts) != 1 || len(parts[0].Offers) != 2 {
		t.Fatalf("%+v", parts)
	}
	// Stored specs that disagree keep them apart.
	known[9], known[353] = builder.PartSummary{Specs: builder.Specs{FormFactor: "ATX"}}, builder.PartSummary{Specs: builder.Specs{FormFactor: "MATX"}}
	if parts := groupParts("", listings, offers, ids, known); len(parts) != 2 {
		t.Fatalf("%+v", parts)
	}
}
