package interview

import (
	"context"
	"log"
	"slices"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/partoffers"
	"shop-assist/internal/shop"
)

const (
	joinOffersTimeout = 5 * time.Second
	// crossCheckTimeout bounds looking a build's parts up in the shops that
	// did not show them; the matcher may ask the AI once per part.
	crossCheckTimeout = 12 * time.Second
)

// listingRefresher is implemented by a store that keeps live prices.
type listingRefresher interface {
	RefreshKnownProducts(context.Context, []shop.Listing) error
}

// joinOffers gives each candidate the live offers of the shops known to sell
// it whose search did not return it, and takes the cheapest as its product.
func (s *Suggester) joinOffers(ctx context.Context, list []candidate) []candidate {
	store, ok := s.o.Parts.(partoffers.Store)
	if !ok || len(list) == 0 {
		return list
	}
	pricer, ok := s.o.Shops.(partoffers.Pricer)
	if !ok {
		return list
	}
	joinCtx, cancel := context.WithTimeout(ctx, joinOffersTimeout)
	defer cancel()
	parts := make([][]shop.Listing, len(list))
	for i, c := range list {
		parts[i] = c.offers
	}
	out := slices.Clone(list)
	var live []shop.Listing
	for i, offers := range partoffers.Missing(joinCtx, store, pricer, parts) {
		var added []shop.Listing
		for _, o := range offers {
			if sellable(o.Listing) {
				added = append(added, o.Listing)
			}
		}
		if len(added) > 0 {
			out[i] = out[i].withOffers(added)
			live = append(live, added...)
		}
	}
	if refresher, ok := s.o.Parts.(listingRefresher); ok && len(live) > 0 {
		saveCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		_ = refresher.RefreshKnownProducts(saveCtx, live) // only a display copy
	}
	slices.SortStableFunc(out, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	return out
}

// withOffers adds offers of the same part and takes the cheapest as product.
func (c candidate) withOffers(added []shop.Listing) candidate {
	c.offers = append(slices.Clone(c.offers), added...)
	slices.SortStableFunc(c.offers, func(a, b shop.Listing) int { return int(sign(*a.PriceTomans - *b.PriceTomans)) })
	c.product = c.offers[0]
	return c
}

// joinShops runs joinOffers over the shortlist, all slots at once.
func (r *run) joinShops(ctx context.Context) {
	var all []candidate
	for _, slot := range neededCategories(r.needs) {
		all = append(all, r.cands[slot]...)
	}
	r.replace(r.s.joinOffers(ctx, all))
}

// replace puts changed candidates in the place of the ones with their ids, in
// the shortlist and in all that was found, so a part has one price. Their
// spec reads move along: another shop's listing is the same part.
func (r *run) replace(changed []candidate) {
	for _, c := range changed {
		for _, lists := range []map[builder.Category][]candidate{r.cands, r.found} {
			list := slices.Clone(lists[c.slot])
			i := slices.IndexFunc(list, func(x candidate) bool { return x.id == c.id })
			if i < 0 {
				continue
			}
			from, to := readKey{list[i].product.Ref, c.category}, readKey{c.product.Ref, c.category}
			r.mu.Lock()
			if read, ok := r.reads[from]; ok && from != to {
				if _, known := r.reads[to]; !known {
					r.reads[to] = read
				}
			}
			if warning := r.pairWarnings[from]; warning != "" && from != to {
				r.pairWarnings[to] = warning
			}
			r.mu.Unlock()
			list[i] = c
			slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
			lists[c.slot] = list
		}
	}
}

// crossCheck looks parts up in the shops that did not show them, by title,
// and takes each at the cheapest shop. joinShops only knows what earlier
// searches matched; a part seen for the first time would otherwise be joined
// with the other shop after the build is shown. Each part is looked up once.
func (r *run) crossCheck(ctx context.Context, parts []candidate) {
	if r.s == nil || r.s.o.Fill == nil {
		return
	}
	var fresh []candidate
	byCategory := map[builder.Category][]shop.Listing{}
	for _, c := range parts {
		if r.crossed[c.id] {
			continue
		}
		if r.crossed == nil {
			r.crossed = map[string]bool{}
		}
		r.crossed[c.id] = true
		fresh = append(fresh, c)
		byCategory[c.category] = append(byCategory[c.category], c.product)
	}
	if len(fresh) == 0 || ctx.Err() != nil {
		return
	}
	start := time.Now()
	checkCtx, cancel := context.WithTimeout(ctx, crossCheckTimeout)
	defer cancel()
	r.s.o.Fill.Compare(checkCtx, byCategory)
	joined := r.s.joinOffers(ctx, fresh)
	r.replace(joined)
	moved := 0
	for _, c := range joined {
		if old, ok := findCandidate(fresh, c.id); ok && old.product.Ref != c.product.Ref {
			moved++
		}
	}
	log.Printf("interview: compared %d parts across shops in %s; %d cheaper elsewhere", len(fresh), time.Since(start).Round(time.Millisecond), moved)
}

// crossCheckPicks is crossCheck for a build, whose prices it brings up to date.
func (r *run) crossCheckPicks(ctx context.Context, a *attempt) *attempt {
	var parts []candidate
	for _, slot := range neededCategories(r.needs) {
		if c, ok := a.picks[slot]; ok {
			parts = append(parts, c)
		}
		// The alternatives are shown with their shops too.
		for _, id := range a.alts[slot][:min(len(a.alts[slot]), maxAlts)] {
			if c, ok := findCandidate(r.cands[slot], id); ok {
				parts = append(parts, c)
			}
		}
	}
	r.crossCheck(ctx, parts)
	for slot, c := range a.picks {
		if now, ok := findCandidate(r.cands[slot], c.id); ok {
			a.picks[slot] = now
		}
	}
	return r.check(a)
}
