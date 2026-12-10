package interview

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

// BrandChoice is a brand the steps offer for a part.
type BrandChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DriveOffer is a drive capacity Digikala sells now, per brand ("" when the
// title names none of the group's brands), with its lowest price.
type DriveOffer struct {
	Brand      string `json:"brand,omitempty"`
	CapacityGB int    `json:"capacityGB"`
	FromTomans int64  `json:"fromTomans"`
}

// GroupChoices is what live Digikala results offer for one part.
type GroupChoices struct {
	Brands []BrandChoice `json:"brands"`
	Offers []DriveOffer  `json:"offers,omitempty"` // drives only
}

// Choices is what the steps offer the visitor to choose from: brands per
// part and drive capacities, read from live Digikala searches (no AI), and
// the use's recommended sizes.
type Choices struct {
	Recommended Recommendation          `json:"recommended"`
	Groups      map[string]GroupChoices `json:"groups"` // motherboard, memory, ssd, hdd
}

// Choices searches Digikala for the motherboard, memory, SSD and HDD the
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
	if failed == len(brandGroups) {
		return Choices{}, unavailable("digikala search", errors.Join(errs...))
	}
	return out, nil
}

func (s *Suggester) groupChoices(ctx context.Context, group string) (GroupChoices, error) {
	slot := groupSlot[group]
	found, err := s.o.Prices.Search(ctx, defaultQueries[slot])
	if err != nil {
		return GroupChoices{Brands: []BrandChoice{}}, err
	}
	counts := map[string]int{}
	offers := map[DriveOffer]int64{} // brand and capacity → lowest price
	var observed []pricing.Product
	for _, product := range found {
		text := titleText(product)
		if !sellable(product) || !fitsSlot(slot, text) {
			continue
		}
		observed = append(observed, product)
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
	s.observe(ctx, Needs{}, slot, observed)
	out := GroupChoices{Brands: []BrandChoice{}}
	for _, b := range brandTable[group] {
		if counts[b.id] > 0 {
			out.Brands = append(out.Brands, BrandChoice{ID: b.id, Name: b.name})
		}
	}
	slices.SortStableFunc(out.Brands, func(x, y BrandChoice) int {
		return cmp.Or(counts[y.ID]-counts[x.ID], cmp.Compare(x.Name, y.Name))
	})
	for key, low := range offers {
		key.FromTomans = low
		out.Offers = append(out.Offers, key)
	}
	slices.SortFunc(out.Offers, func(x, y DriveOffer) int {
		return cmp.Or(cmp.Compare(x.CapacityGB, y.CapacityGB), cmp.Compare(x.Brand, y.Brand))
	})
	return out, nil
}
