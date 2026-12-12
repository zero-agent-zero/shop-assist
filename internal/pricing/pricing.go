// Package pricing turns a fetched shop listing into the offer stored on a
// build selection, and signs offers so a client cannot forge a price.
package pricing

import (
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// Refresh builds a new offer from a fetched listing, keeping the previous
// price and its time when the listing has no sellable price now.
func Refresh(previous *builder.Offer, product shop.Listing, now time.Time) builder.Offer {
	q := builder.Offer{
		Shop:      product.Ref.Shop,
		ListingID: product.Ref.ID,
		Title:     product.Title,
		URL:       product.URL,
		Image:     product.Image,
		InStock:   product.InStock,
		CheckedAt: now,
	}
	same := previous != nil && previous.Shop == product.Ref.Shop && previous.ListingID == product.Ref.ID
	if same {
		if q.Title == "" {
			q.Title = previous.Title
		}
		if q.URL == "" {
			q.URL = previous.URL
		}
		if q.Image == "" {
			q.Image = previous.Image
		}
	}
	switch {
	case product.PriceTomans != nil:
		price := *product.PriceTomans
		q.PriceTomans = &price
		q.FetchedAt = now
	case same && previous.PriceTomans != nil:
		price := *previous.PriceTomans
		q.PriceTomans = &price
		q.FetchedAt = previous.FetchedAt
	}
	return q
}

// Gone marks a previously quoted listing that its shop no longer has.
func Gone(previous builder.Offer, now time.Time) builder.Offer {
	q := previous
	if previous.PriceTomans != nil {
		price := *previous.PriceTomans
		q.PriceTomans = &price
	}
	q.InStock = false
	q.CheckedAt = now
	return q
}
