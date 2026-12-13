package interview

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

const (
	joinOffersTimeout = 5 * time.Second
	joinOffersWorkers = 8
	// joinOffersEach bounds the listings priced live for one part.
	joinOffersEach = 3
)

// offerLister is implemented by a part store that keeps every shop's offer.
type offerLister interface {
	PartOffers(context.Context, shop.Ref) ([]builder.Offer, error)
}

// listingPricer is implemented by a registry that can price one listing live.
type listingPricer interface {
	Listing(context.Context, shop.Ref) (shop.Listing, error)
}

// listingRefresher is implemented by a store that keeps live prices.
type listingRefresher interface {
	RefreshKnownProducts(context.Context, []shop.Listing) error
}

// joinOffers gives each candidate the offers of the shops whose search did
// not return the part but that are known to sell it. A shop's search for "power
// supply" shows only some of its power supplies, so without this a part is
// bought at the one shop that listed it though another sells it for less.
// The store says which listings are the same part; their prices are read
// live. What cannot be read in time is left out.
func (s *Suggester) joinOffers(ctx context.Context, list []candidate) []candidate {
	store, ok := s.o.Parts.(offerLister)
	if !ok || len(list) == 0 {
		return list
	}
	pricer, ok := s.o.Shops.(listingPricer)
	if !ok {
		return list
	}
	joinCtx, cancel := context.WithTimeout(ctx, joinOffersTimeout)
	defer cancel()
	out := slices.Clone(list)
	slots := make(chan struct{}, joinOffersWorkers)
	var mu sync.Mutex
	var live []shop.Listing
	var wg sync.WaitGroup
	for i := range out {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-joinCtx.Done():
				return
			}
			added := missingOffers(joinCtx, store, pricer, out[i])
			if len(added) == 0 {
				return
			}
			out[i] = out[i].withOffers(added)
			mu.Lock()
			live = append(live, added...)
			mu.Unlock()
		})
	}
	wg.Wait()
	if refresher, ok := s.o.Parts.(listingRefresher); ok && len(live) > 0 {
		saveCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_ = refresher.RefreshKnownProducts(saveCtx, live) // only a display copy
	}
	slices.SortStableFunc(out, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	return out
}

// missingOffers reads the live offers of the shops a candidate lacks.
func missingOffers(ctx context.Context, store offerLister, pricer listingPricer, c candidate) []shop.Listing {
	stored, err := store.PartOffers(ctx, c.product.Ref)
	if err != nil {
		return nil
	}
	var out []shop.Listing
	asked := 0
	for _, o := range stored {
		if asked == joinOffersEach {
			break
		}
		if slices.ContainsFunc(c.offers, func(l shop.Listing) bool { return l.Ref.Shop == o.Shop }) {
			continue
		}
		asked++
		l, err := pricer.Listing(ctx, shop.Ref{Shop: o.Shop, ID: o.ListingID})
		if err != nil {
			continue
		}
		l.Title, l.URL, l.Image = cmp.Or(l.Title, o.Title), cmp.Or(l.URL, o.URL), cmp.Or(l.Image, o.Image)
		if sellable(l) {
			out = append(out, l)
		}
	}
	return out
}

// withOffers adds offers of the same part and takes the cheapest as product.
func (c candidate) withOffers(added []shop.Listing) candidate {
	c.offers = append(slices.Clone(c.offers), added...)
	slices.SortStableFunc(c.offers, func(a, b shop.Listing) int { return int(sign(*a.PriceTomans - *b.PriceTomans)) })
	c.product = c.offers[0]
	return c
}

// joinShops runs joinOffers over the shortlist, all slots at once, and keeps
// the copies in found the same, so each part has one price and one spec read.
func (r *run) joinShops(ctx context.Context) {
	var all []candidate
	for _, slot := range neededCategories(r.needs) {
		all = append(all, r.cands[slot]...)
	}
	joined := map[builder.Category][]candidate{}
	for _, c := range r.s.joinOffers(ctx, all) {
		joined[c.slot] = append(joined[c.slot], c)
	}
	for slot, list := range joined {
		r.cands[slot] = list
		found := slices.Clone(r.found[slot])
		for i, c := range found {
			if j, ok := findCandidate(list, c.id); ok {
				found[i] = j
			}
		}
		if r.found != nil {
			r.found[slot] = found
		}
	}
}
