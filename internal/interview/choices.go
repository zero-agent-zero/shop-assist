package interview

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// BrandChoice is a brand the steps offer for a part.
type BrandChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// NameFa is the Persian spelling, for searching a long list.
	NameFa string `json:"nameFa,omitempty"`
}

// DriveOffer is a drive capacity the shops sell now, per brand ("" when the
// title names none of the group's brands), with its lowest price.
type DriveOffer struct {
	Brand      string `json:"brand,omitempty"`
	CapacityGB int    `json:"capacityGB"`
	FromTomans int64  `json:"fromTomans"`
}

// GroupChoices is what live shop results offer for one part.
type GroupChoices struct {
	Brands []BrandChoice `json:"brands"`
	Offers []DriveOffer  `json:"offers,omitempty"` // drives only
}

// Choices is what the steps offer the visitor to choose from: brands per
// part and drive capacities, read from live shop searches (no AI), and
// the use's recommended sizes.
type Choices struct {
	Recommended Recommendation          `json:"recommended"`
	Groups      map[string]GroupChoices `json:"groups"` // motherboard, memory, ssd, hdd
}

// ChoiceStore keeps what the steps offer, per group (postgres.Store).
type ChoiceStore interface {
	ChoiceGroup(ctx context.Context, name string) (raw []byte, complete bool, at time.Time, found bool, err error)
	SaveChoiceGroup(ctx context.Context, name string, raw []byte, complete bool, at time.Time) error
}

const (
	defaultChoicesRefresh = 12 * time.Hour
	// partialRetry is how soon a group read with a shop or the AI check
	// failing is read again.
	partialRetry = 30 * time.Minute
	// choicesTick is how often the background looks for groups due a read.
	choicesTick = 10 * time.Minute
	// groupReadTime bounds one group's background read.
	groupReadTime = 90 * time.Second
)

// brandLister is Shops that can also list a part's makers (shop.Registry);
// brand groups are named like shop's parts.
type brandLister interface {
	Brands(ctx context.Context, part string) ([]shop.Brand, []string)
}

// Choices searches the shops for the motherboard, memory, SSD and HDD the
// interview would search for and lists the brands and drive capacities the
// sellable results name. A group whose search fails is left empty; when
// every search fails the choices are unavailable.
func (s *Suggester) Choices(ctx context.Context, use, detail string) (Choices, error) {
	recommended, err := Recommend(use, detail)
	if err != nil {
		return Choices{}, err
	}
	out := Choices{Recommended: recommended, Groups: map[string]GroupChoices{}}
	results := make([]GroupChoices, len(brandGroups))
	errs := make([]error, len(brandGroups))
	var wg sync.WaitGroup
	for i, group := range brandGroups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = s.groupChoices(ctx, group)
		}()
	}
	wg.Wait()
	failed := 0
	for i, group := range brandGroups {
		if errs[i] != nil {
			failed++
		}
		out.Groups[group] = results[i]
	}
	// Only the searched groups say whether the shops answer at all.
	if failed == len(brandGroups)-len(listOnly) {
		return Choices{}, unavailable("shop search", errors.Join(errs...))
	}
	return out, nil
}

// groupChoices answers one group from the store, however old: the
// background keeps it fresh. Only a group never read is read from the shops
// while the visitor waits, and stored.
func (s *Suggester) groupChoices(ctx context.Context, group string) (GroupChoices, error) {
	if s.o.Choices != nil {
		raw, _, _, found, err := s.o.Choices.ChoiceGroup(ctx, group)
		if err != nil {
			log.Printf("interview: could not read stored %s choices", group)
		}
		var hit GroupChoices
		if found && json.Unmarshal(raw, &hit) == nil {
			return hit, nil
		}
	}
	out, complete, err := s.readGroup(ctx, group)
	if err == nil {
		// Worth keeping even when the request has run out of time.
		s.saveGroup(context.WithoutCancel(ctx), group, out, complete)
	}
	return out, err
}

// readGroup reads one group's choices from the shops.
func (s *Suggester) readGroup(ctx context.Context, group string) (GroupChoices, bool, error) {
	if listOnly[group] {
		return s.listChoices(ctx, group)
	}
	return s.searchChoices(ctx, group)
}

func (s *Suggester) saveGroup(ctx context.Context, group string, out GroupChoices, complete bool) {
	if s.o.Choices == nil {
		return
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := s.o.Choices.SaveChoiceGroup(ctx, group, raw, complete, s.o.Now()); err != nil {
		log.Printf("interview: could not store %s choices", group)
	}
}

// RunChoices keeps the stored choices fresh until ctx ends: at once, then
// every 10 minutes, it reads again each group that is missing, older than
// ChoicesRefresh, or was read incompletely over 30 minutes ago.
func (s *Suggester) RunChoices(ctx context.Context) {
	if s.o.Choices == nil {
		return
	}
	tried := map[string]time.Time{}
	for {
		s.refreshChoices(ctx, tried)
		select {
		case <-ctx.Done():
			return
		case <-time.After(choicesTick):
		}
	}
}

// refreshChoices reads the groups that are due, one at a time. A read that
// fails, or misses a shop while a complete one is stored, keeps the stored
// one; it is tried again after partialRetry.
func (s *Suggester) refreshChoices(ctx context.Context, tried map[string]time.Time) {
	refresh := cmp.Or(s.o.ChoicesRefresh, defaultChoicesRefresh)
	for _, group := range brandGroups {
		if ctx.Err() != nil {
			return
		}
		now := s.o.Now()
		_, complete, at, found, err := s.o.Choices.ChoiceGroup(ctx, group)
		if err != nil {
			continue
		}
		due := !found || now.Sub(at) >= refresh || (!complete && now.Sub(at) >= partialRetry)
		if !due || now.Sub(tried[group]) < partialRetry {
			continue
		}
		tried[group] = now
		read, cancel := context.WithTimeout(ctx, groupReadTime)
		out, fresh, err := s.readGroup(read, group)
		cancel()
		switch {
		case err != nil:
			log.Printf("interview: %s choices not refreshed: %v", group, err)
		case !fresh && found && complete:
			log.Printf("interview: %s choices read incompletely; keeping the stored ones", group)
		default:
			s.saveGroup(ctx, group, out, fresh)
		}
	}
}

// listChoices reads one group's makers from the shops' brand filters, in the
// table's order.
func (s *Suggester) listChoices(ctx context.Context, group string) (GroupChoices, bool, error) {
	out := GroupChoices{Brands: []BrandChoice{}}
	lister, ok := s.o.Shops.(brandLister)
	if !ok {
		return out, false, nil
	}
	listed, failed := lister.Brands(ctx, group)
	offered := offeredBrands(group, listed)
	for _, b := range brandTable[group] {
		if offered[b.id] {
			out.Brands = append(out.Brands, BrandChoice{ID: b.id, Name: b.name, NameFa: persianName(b)})
		}
	}
	return out, len(failed) == 0, nil
}

// offeredBrands are the ids of the makers the shops' filter entries name.
func offeredBrands(group string, listed []shop.Brand) map[string]bool {
	offered := map[string]bool{}
	for _, entry := range listed {
		id, known := listedBrand(group, entry)
		if !known {
			log.Printf("interview: %s brand %q is not in the brand list", group, entry.Name)
		}
		offered[id] = true
	}
	return offered
}

// searchChoices reads one group's choices from live searches. complete is
// false when a shop failed or the AI could not check every listing.
func (s *Suggester) searchChoices(ctx context.Context, group string) (_ GroupChoices, complete bool, _ error) {
	slot := groupSlot[group]
	// The shops' brand filters name makers the first results miss; they are
	// asked beside the search, within the same time.
	var listed []shop.Brand
	var unlisted []string // shops whose filter failed
	var wg sync.WaitGroup
	if lister, ok := s.o.Shops.(brandLister); ok {
		wg.Add(1)
		go func() {
			defer wg.Done()
			listed, unlisted = lister.Brands(ctx, group)
		}()
	}
	found, failed, err := s.searchShops(ctx, defaultQueries[slot])
	wg.Wait()
	if err != nil {
		return GroupChoices{Brands: []BrandChoice{}}, false, err
	}
	counts := map[string]int{}
	offers := map[DriveOffer]int64{} // brand and capacity → lowest price
	var fitting []shop.Listing
	for _, product := range found {
		if sellable(product) && fitsSlot(slot, titleText(product)) {
			fitting = append(fitting, product)
		}
	}
	// A brand chip is not an offer: when the AI cannot check a listing in
	// time its brand is still named, but only checked parts are stored, and a
	// build checks again.
	kept, unchecked := fitting, []shop.Listing(nil)
	if s.o.Check != nil && len(fitting) > 0 {
		kept, unchecked = s.o.Check.Filter(ctx, categoryOf(slot), fitting)
	}
	for _, product := range slices.Concat(kept, unchecked) {
		text := titleText(product)
		id := brandOf(group, text)
		if id != "" {
			counts[id]++
		}
		if categoryOf(slot) != builder.Storage {
			continue
		}
		gb := capacityGB(text)
		if gb < minDriveGB || gb > maxDriveGB {
			continue
		}
		key := DriveOffer{Brand: id, CapacityGB: gb}
		if low, ok := offers[key]; !ok || *product.PriceTomans < low {
			offers[key] = *product.PriceTomans
		}
	}
	s.observe(ctx, Needs{}, slot, kept)
	out := GroupChoices{Brands: []BrandChoice{}}
	offered := offeredBrands(group, listed)
	// Brands in the results come first, by how often they appear; the rest by name.
	for _, b := range brandTable[group] {
		if counts[b.id] > 0 || offered[b.id] {
			out.Brands = append(out.Brands, BrandChoice{ID: b.id, Name: b.name, NameFa: persianName(b)})
		}
	}
	slices.SortStableFunc(out.Brands, func(x, y BrandChoice) int {
		return cmp.Or(counts[y.ID]-counts[x.ID], cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)))
	})
	for key, low := range offers {
		key.FromTomans = low
		out.Offers = append(out.Offers, key)
	}
	slices.SortFunc(out.Offers, func(x, y DriveOffer) int {
		return cmp.Or(cmp.Compare(x.CapacityGB, y.CapacityGB), cmp.Compare(x.Brand, y.Brand))
	})
	return out, len(failed) == 0 && len(unlisted) == 0 && len(unchecked) == 0, nil
}
