package builder

import "time"

// Offer is a snapshot of one shop's listing of a part and its last known price.
// A selection with no offer has a manual price.
type Offer struct {
	Shop        string    `json:"shop"`
	ListingID   string    `json:"listingId"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Image       string    `json:"image,omitempty"`
	PriceTomans *int64    `json:"priceTomans"` // nil: never had a sellable price
	FetchedAt   time.Time `json:"fetchedAt"`   // when PriceTomans was fetched
	InStock     bool      `json:"inStock"`
	CheckedAt   time.Time `json:"checkedAt"` // last refresh attempt that reached the shop
}

// ShopTotal is the part of a build total priced from one shop.
type ShopTotal struct {
	Tomans   int64      `json:"tomans"`
	Count    int        `json:"count"`
	OldestAt *time.Time `json:"oldestAt,omitempty"`
}

// PriceBreakdown splits a build total by where each price came from.
type PriceBreakdown struct {
	ManualTomans int64                `json:"manualTomans"`
	ManualCount  int                  `json:"manualCount"`
	Shops        map[string]ShopTotal `json:"shops"`
}

// Breakdown totals priced selections by source. A selection without an offer
// counts as manual; unpriced selections count in neither bucket.
func Breakdown(selections []Selection) PriceBreakdown {
	b := PriceBreakdown{Shops: map[string]ShopTotal{}}
	for _, selection := range selections {
		line := selection.LineTomans()
		if line == nil {
			continue
		}
		o := selection.Offer
		if o == nil {
			b.ManualTomans += *line
			b.ManualCount++
			continue
		}
		t := b.Shops[o.Shop]
		t.Tomans += *line
		t.Count++
		if t.OldestAt == nil || o.FetchedAt.Before(*t.OldestAt) {
			at := o.FetchedAt
			t.OldestAt = &at
		}
		b.Shops[o.Shop] = t
	}
	return b
}

// PartSummary is what the store knows about a stored part, for search results.
type PartSummary struct {
	Category Category
	Title    string
	TitleEn  string
	Specs    Specs
}
