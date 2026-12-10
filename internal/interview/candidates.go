package interview

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

const (
	maxPerSource  = 6 // Digikala candidates per category
	maxTitleRunes = 100
)

// candidate is one part the AI may pick: a Digikala search result for a slot.
type candidate struct {
	id       string // "d:<productId>"
	slot     builder.Category
	category builder.Category
	product  pricing.Product
	units    int           // packs the build takes (memory sticks), 0 means 1
	specs    builder.Specs // read from the title: a drive's type and capacity
}

func (c candidate) title() string { return strings.TrimSpace(c.product.Title) }

func (c candidate) price() int64 { return *c.product.PriceTomans }

func (c candidate) count() int { return max(c.units, 1) }

// line is the price of every pack the build takes.
func (c candidate) line() int64 { return c.price() * int64(c.count()) }

func findCandidate(list []candidate, id string) (candidate, bool) {
	i := slices.IndexFunc(list, func(c candidate) bool { return c.id == id })
	if i < 0 {
		return candidate{}, false
	}
	return list[i], true
}

func sellable(p pricing.Product) bool {
	return p.ID > 0 && p.InStock && p.PriceTomans != nil && *p.PriceTomans > 0 && *p.PriceTomans <= builder.MaxPriceTomans &&
		strings.TrimSpace(p.Title) != ""
}

func targetTomans(needs Needs, category builder.Category) int64 {
	return int64(needs.Parts[category].Share * float64(needs.BudgetTomans))
}

func unavailable(what string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, what, err)
}

// candidates searches Digikala live for every needed slot, keeps the
// sellable results of the chosen brand that fit the chosen size, and offers
// the maxPerSource priced nearest the slot's target. When the first search
// leaves nothing of the chosen size, a second one names the size. Stored
// catalog parts are never candidates. Candidates are not pre-filtered by
// specs: compatibility is checked after the pick. Every needed slot gets at
// least one candidate, or the suggestion is unavailable.
func (s *Suggester) candidates(ctx context.Context, needs Needs) (map[builder.Category][]candidate, error) {
	out := map[builder.Category][]candidate{}
	for _, slot := range slotOrder {
		need, ok := needs.Parts[slot]
		if !ok {
			continue
		}
		brand := brandFor(needs, slot)
		queries := []string{brandQuery(slot, need.Query, brand)}
		if word := sizeWord(needs, slot); word != "" {
			queries = append(queries, brandQuery(slot, need.Query+" "+word, brand))
		}
		var list []candidate
		for _, query := range queries {
			if len(list) > 0 {
				break
			}
			found, err := s.o.Prices.Search(ctx, query)
			if err != nil {
				return nil, unavailable("digikala search", err)
			}
			var observed []pricing.Product
			for _, product := range found {
				id := "d:" + strconv.FormatInt(product.ID, 10)
				text := titleText(product)
				if !sellable(product) || !matchesBrand(slot, brand, product.Title+" "+product.TitleEn) || !fitsSlot(slot, text) {
					continue
				}
				observed = append(observed, product)
				if _, dup := findCandidate(list, id); dup {
					continue
				}
				cand, ok := fitNeed(needs, candidate{id: id, slot: slot, category: categoryOf(slot), product: product}, text)
				if ok {
					list = append(list, cand)
				}
			}
			s.observe(ctx, needs, slot, observed)
		}
		switch {
		case len(list) == 0 && sized(needs, slot):
			return nil, fmt.Errorf("%w: no %s %s of the chosen size", ErrChoiceUnavailable, brand, slot)
		case len(list) == 0 && brand != "":
			return nil, fmt.Errorf("%w: no %s %s candidates", ErrBrandUnavailable, brand, slot)
		case len(list) == 0:
			return nil, fmt.Errorf("%w: no %s candidates", ErrUnavailable, slot)
		}
		out[slot] = closest(list, targetTomans(needs, slot))
	}
	return out, nil
}

// sized reports whether the visitor chose a size for the slot's part.
func sized(needs Needs, slot builder.Category) bool {
	switch slot {
	case builder.Memory:
		return needs.MemoryGB > 0
	case builder.Storage:
		return needs.SSDGB > 0
	case SlotHDD:
		return needs.HDDGB > 0
	}
	return false
}

// sizeWord is the chosen size as Digikala titles write it, or "".
func sizeWord(needs Needs, slot builder.Category) string {
	gb := 0
	switch slot {
	case builder.Memory:
		if needs.MemoryGB > 0 {
			gb = needs.MemoryGB / needs.MemorySticks
		}
	case builder.Storage:
		gb = needs.SSDGB
	case SlotHDD:
		gb = needs.HDDGB
	}
	switch {
	case gb == 0:
		return ""
	case gb >= 1000 && gb%1000 == 0:
		return strconv.Itoa(gb/1000) + " ترابایت"
	}
	return strconv.Itoa(gb) + " گیگابایت"
}

// fitNeed fills in what the title says a candidate is and reports whether it
// fits the chosen size: a memory pack whose sticks are the chosen size and
// add up to the chosen layout (units is then the packs needed), or a drive of
// the chosen capacity.
func fitNeed(needs Needs, c candidate, text string) (candidate, bool) {
	switch c.category {
	case builder.Memory:
		if needs.MemoryGB == 0 {
			return c, true
		}
		sticks, stickGB := memoryPack(text)
		if sticks == 0 || stickGB != needs.MemoryGB/needs.MemorySticks || needs.MemorySticks%sticks != 0 {
			return c, false
		}
		c.units = needs.MemorySticks / sticks
		c.specs = builder.Specs{StickGB: stickGB, Sticks: sticks}
		return c, c.units <= builder.MaxMemoryCount
	case builder.Storage:
		c.specs.DriveType = driveTypeOf(c.slot, text)
		if gb := capacityGB(text); gb >= minDriveGB && gb <= maxDriveGB {
			c.specs.CapacityGB = gb
		}
		want := needs.SSDGB
		if c.slot == SlotHDD {
			want = needs.HDDGB
		}
		return c, want == 0 || c.specs.CapacityGB == want
	}
	return c, true
}

// closest keeps the maxPerSource candidates priced nearest the target, cheapest first.
func closest(list []candidate, target int64) []candidate {
	distance := func(c candidate) int64 {
		d := c.line() - target
		if d < 0 {
			return -d
		}
		return d
	}
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(distance(a) - distance(b))) })
	if len(list) > maxPerSource {
		list = list[:maxPerSource]
	}
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	return list
}

func sign(v int64) int64 {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}
