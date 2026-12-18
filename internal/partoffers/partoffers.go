// Package partoffers finds what the shops a search did not show ask for a
// part. A shop's search returns only some of what it sells, so a part known
// to be sold by two shops often comes back from one of them; showing or
// buying it there alone hides the other shop's price, or that it sells the
// part but is out of it. The store says which listings are the same part;
// their prices are always read live.
package partoffers

import (
	"cmp"
	"context"
	"errors"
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

// Offer is another shop's listing of a part. Live is false when the shop did
// not answer in time: the shop is known to sell the part, its price is not.
type Offer struct {
	shop.Listing
	Live bool
}

// Missing returns, for each part given by its known listings, the offers of
// the shops those listings lack: all that are in stock, or one that is not.
func Missing(ctx context.Context, store Store, pricer Pricer, parts [][]shop.Listing) [][]Offer {
	out := make([][]Offer, len(parts))
	slots := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i, known := range parts {
		if len(known) == 0 {
			continue
		}
		wg.Go(func() {
			out[i] = missing(ctx, store, pricer, slots, known)
		})
	}
	wg.Wait()
	return out
}

func missing(ctx context.Context, store Store, pricer Pricer, slots chan struct{}, known []shop.Listing) []Offer {
	stored, err := store.PartOffers(ctx, known[0].Ref)
	if err != nil {
		return nil
	}
	var ask []builder.Offer
	for _, o := range stored {
		if len(ask) == perPart {
			break
		}
		if !slices.ContainsFunc(known, func(l shop.Listing) bool { return l.Ref.Shop == o.Shop }) {
			ask = append(ask, o)
		}
	}
	// Read at once, kept in the stored order.
	read := make([]Offer, len(ask))
	have := make([]bool, len(ask))
	var wg sync.WaitGroup
	for i, o := range ask {
		wg.Go(func() { read[i], have[i] = readLive(ctx, pricer, slots, o) })
	}
	wg.Wait()
	var out []Offer
	sells := map[string]bool{}
	for i, offer := range read {
		if !have[i] {
			continue
		}
		sells[ask[i].Shop] = sells[ask[i].Shop] || sellable(offer)
		out = append(out, offer)
	}
	// A shop out of the part is shown once, and not next to its own offer.
	shown := map[string]bool{}
	return slices.DeleteFunc(out, func(o Offer) bool {
		if sellable(o) {
			return false
		}
		drop := sells[o.Ref.Shop] || shown[o.Ref.Shop]
		shown[o.Ref.Shop] = true
		return drop
	})
}

func sellable(o Offer) bool { return o.InStock && o.PriceTomans != nil && *o.PriceTomans > 0 }

// readLive prices a stored offer live. It is false when the shop no longer has
// the listing.
func readLive(ctx context.Context, pricer Pricer, slots chan struct{}, o builder.Offer) (Offer, bool) {
	ref := shop.Ref{Shop: o.Shop, ID: o.ListingID}
	unread := Offer{Listing: shop.Listing{Ref: ref, Title: o.Title, URL: o.URL, Image: o.Image, InStock: o.InStock}}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return unread, true
	}
	l, err := pricer.Listing(ctx, ref)
	if errors.Is(err, shop.ErrNotFound) {
		return Offer{}, false
	}
	if err != nil {
		return unread, true
	}
	l.Title, l.URL, l.Image = cmp.Or(strings.TrimSpace(l.Title), o.Title), cmp.Or(l.URL, o.URL), cmp.Or(l.Image, o.Image)
	return Offer{Listing: l, Live: true}, true
}
