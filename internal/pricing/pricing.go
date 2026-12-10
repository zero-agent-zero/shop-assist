// Package pricing defines where live prices come from and how a fetched
// product becomes a quote stored on a build selection.
package pricing

import (
	"context"
	"errors"
	"time"

	"shop-assist/internal/builder"
)

// Product is a product as reported by a price source.
type Product struct {
	ID          int64
	Title       string
	TitleEn     string // the English title, when the source has one
	URL         string
	Image       string
	PriceTomans *int64 // nil when not sellable
	InStock     bool
}

// PriceSource looks products up in an external catalog.
type PriceSource interface {
	Search(ctx context.Context, query string) ([]Product, error)
	Product(ctx context.Context, id int64) (Product, error)
}

var (
	// ErrUnavailable means the source could not be reached or answered badly.
	ErrUnavailable = errors.New("price source unavailable")
	// ErrNotFound means the source has no such product.
	ErrNotFound = errors.New("product not found")
)

// Refresh builds a new quote from a fetched product, keeping the previous
// price and its time when the product has no sellable price now.
func Refresh(previous *builder.DigikalaQuote, product Product, now time.Time) builder.DigikalaQuote {
	q := builder.DigikalaQuote{
		ProductID: product.ID,
		Title:     product.Title,
		URL:       product.URL,
		Image:     product.Image,
		InStock:   product.InStock,
		CheckedAt: now,
	}
	same := previous != nil && previous.ProductID == product.ID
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

// Gone marks a previously quoted product that Digikala no longer has.
func Gone(previous builder.DigikalaQuote, now time.Time) builder.DigikalaQuote {
	q := previous
	if previous.PriceTomans != nil {
		price := *previous.PriceTomans
		q.PriceTomans = &price
	}
	q.InStock = false
	q.CheckedAt = now
	return q
}

// SpecRow is one line of a product's specification table.
type SpecRow struct{ Group, Title, Value string }

// ProductSpecs is a product's title and its specification table.
type ProductSpecs struct {
	Title string    // title_fa, plus " / "+title_en when both exist and differ
	Rows  []SpecRow // empty when the table is missing or unreadable
}

// SpecSource is optional: handlers type-assert a PriceSource for it.
type SpecSource interface {
	Specs(ctx context.Context, id int64) (ProductSpecs, error)
}
