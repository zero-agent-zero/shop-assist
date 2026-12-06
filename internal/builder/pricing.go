package builder

import "time"

const (
	PriceManual   = "manual"
	PriceDigikala = "digikala"
)

// DigikalaQuote is a snapshot of a Digikala product and its last known price.
type DigikalaQuote struct {
	ProductID   int64     `json:"productId"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	Image       string    `json:"image,omitempty"`
	PriceTomans *int64    `json:"priceTomans"` // nil: never had a sellable price
	FetchedAt   time.Time `json:"fetchedAt"`   // when PriceTomans was fetched
	InStock     bool      `json:"inStock"`
	CheckedAt   time.Time `json:"checkedAt"` // last refresh attempt that reached Digikala
}

// PriceBreakdown splits a build total by where each price came from.
type PriceBreakdown struct {
	ManualTomans     int64      `json:"manualTomans"`
	ManualCount      int        `json:"manualCount"`
	DigikalaTomans   int64      `json:"digikalaTomans"`
	DigikalaCount    int        `json:"digikalaCount"`
	OldestDigikalaAt *time.Time `json:"oldestDigikalaAt,omitempty"`
}

// Breakdown totals priced selections by source. An empty source counts as
// manual; unpriced selections count in neither bucket.
func Breakdown(selections []Selection) PriceBreakdown {
	var b PriceBreakdown
	for _, selection := range selections {
		if selection.PriceTomans == nil {
			continue
		}
		if selection.PriceSource != PriceDigikala {
			b.ManualTomans += *selection.PriceTomans
			b.ManualCount++
			continue
		}
		b.DigikalaTomans += *selection.PriceTomans
		b.DigikalaCount++
		if q := selection.Digikala; q != nil && (b.OldestDigikalaAt == nil || q.FetchedAt.Before(*b.OldestDigikalaAt)) {
			at := q.FetchedAt
			b.OldestDigikalaAt = &at
		}
	}
	return b
}
