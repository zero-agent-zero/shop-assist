// Package partoffers finds what the shops a search did not show ask for a
// part. A shop's search returns only some of what it sells, so a part known
// to be sold by two shops often comes back from one of them; showing or
// buying it there alone hides the other shop's price. The store says which
// listings are the same part; their prices are always read live.
package partoffers

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// Store keeps every shop's offer of a part.
type Store interface {
	PartOffers(context.Context, shop.Ref) ([]builder.Offer, error)
}

// Pricer prices one listing live (shop.Registry).
type Pricer interface {
	Listing(context.Context, shop.Ref) (shop.Listing, error)
}

const (
	workers = 8
	// perPart bounds the listings priced live for one part.
	perPart = 3
)

// Missing returns, for each part given by its known listings, the live
// in-stock offers of the shops those listings lack. What cannot be read
// before ctx ends is left out.
func Missing(ctx context.Context, store Store, pricer Pricer, parts [][]shop.Listing) [][]shop.Listing {
	out := make([][]shop.Listing, len(parts))
	slots := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, known := range parts {
		if len(known) == 0 {
			continue
		}
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				out[i] = missing(ctx, store, pricer, known)
			case <-ctx.Done():
			}
		})
	}
	wg.Wait()
	return out
}

func missing(ctx context.Context, store Store, pricer Pricer, known []shop.Listing) []shop.Listing {
	stored, err := store.PartOffers(ctx, known[0].Ref)
	if err != nil {
		return nil
	}
	var out []shop.Listing
	asked := 0
	for _, o := range stored {
		if asked == perPart {
			break
		}
		if slices.ContainsFunc(known, func(l shop.Listing) bool { return l.Ref.Shop == o.Shop }) {
			continue
		}
		asked++
		l, err := pricer.Listing(ctx, shop.Ref{Shop: o.Shop, ID: o.ListingID})
		if err != nil {
			continue
		}
		l.Title, l.URL, l.Image = cmp.Or(strings.TrimSpace(l.Title), o.Title), cmp.Or(l.URL, o.URL), cmp.Or(l.Image, o.Image)
		if l.InStock && l.PriceTomans != nil && *l.PriceTomans > 0 {
			out = append(out, l)
		}
	}
	return out
}
