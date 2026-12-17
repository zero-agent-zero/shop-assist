package partoffers

import (
	"context"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

type stored []builder.Offer

func (s stored) PartOffers(context.Context, shop.Ref) ([]builder.Offer, error) { return s, nil }

type live map[string]shop.Listing

func (p live) Listing(_ context.Context, ref shop.Ref) (shop.Listing, error) {
	if l, ok := p[ref.ID]; ok {
		return l, nil
	}
	if ref.ID == "gone" {
		return shop.Listing{}, shop.ErrNotFound
	}
	return shop.Listing{}, shop.ErrUnavailable
}

// Production, 2026-12-18: 60 of 141 parts known in both shops were in stock in
// one, and a search showed them as if the other did not sell them.
func TestMissingShowsShopsOutOfThePart(t *testing.T) {
	price := int64(100)
	tl := func(id string) shop.Ref { return shop.Ref{Shop: "technolife", ID: id} }
	offer := func(id string) builder.Offer {
		return builder.Offer{Shop: "technolife", ListingID: id, Title: "t" + id, InStock: true, PriceTomans: &price}
	}
	known := [][]shop.Listing{{{Ref: shop.Ref{Shop: "digikala", ID: "1"}}}}
	shops := live{
		"in":   {Ref: tl("in"), InStock: true, PriceTomans: &price},
		"out":  {Ref: tl("out")},
		"out2": {Ref: tl("out2")},
	}
	for name, c := range map[string]struct {
		stored stored
		want   []string
		live   bool
	}{
		"sold out":                 {stored{offer("out"), offer("out2")}, []string{"out"}, true},
		"in stock beats sold out":  {stored{offer("out"), offer("in")}, []string{"in"}, true},
		"shop did not answer":      {stored{offer("silent")}, []string{"silent"}, false},
		"listing no longer exists": {stored{offer("gone")}, nil, false},
	} {
		got := Missing(context.Background(), c.stored, shops, known)[0]
		if len(got) != len(c.want) {
			t.Errorf("%s: %+v", name, got)
			continue
		}
		for i, o := range got {
			if o.Ref.ID != c.want[i] || o.Live != c.live || !o.Live && o.PriceTomans != nil {
				t.Errorf("%s: %+v", name, o)
			}
		}
	}

	// Out of time: the shop is still named, without a price.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := Missing(ctx, stored{offer("in")}, live{}, known)[0]; len(got) != 1 || got[0].Live || got[0].PriceTomans != nil {
		t.Errorf("out of time: %+v", got)
	}
}
