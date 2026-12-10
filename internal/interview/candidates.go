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

// candidate is one part the AI may pick: a Digikala search result.
type candidate struct {
	id       string // "d:<productId>"
	category builder.Category
	product  pricing.Product
}

func (c candidate) title() string { return strings.TrimSpace(c.product.Title) }

func (c candidate) price() int64 { return *c.product.PriceTomans }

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

// candidates searches Digikala live for every needed category, keeps the
// sellable results of the chosen brand, and offers the maxPerSource priced
// nearest the category's target. Stored catalog parts are never candidates.
// Candidates are not pre-filtered by specs: compatibility is checked after
// the pick. Every needed category gets at least one candidate, or the
// suggestion is unavailable.
func (s *Suggester) candidates(ctx context.Context, needs Needs) (map[builder.Category][]candidate, error) {
	out := map[builder.Category][]candidate{}
	for _, category := range builder.Categories {
		need, ok := needs.Parts[category]
		if !ok {
			continue
		}
		brand := brandFor(needs, category)
		found, err := s.o.Prices.Search(ctx, brandQuery(category, need.Query, brand))
		if err != nil {
			return nil, unavailable("digikala search", err)
		}
		var list []candidate
		for _, product := range found {
			id := "d:" + strconv.FormatInt(product.ID, 10)
			if !sellable(product) || !matchesBrand(category, brand, product.Title) {
				continue
			}
			if _, dup := findCandidate(list, id); dup {
				continue
			}
			list = append(list, candidate{id: id, category: category, product: product})
		}
		if len(list) == 0 && brand != "" {
			return nil, fmt.Errorf("%w: no %s %s candidates", ErrBrandUnavailable, brand, category)
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("%w: no %s candidates", ErrUnavailable, category)
		}
		out[category] = closest(list, targetTomans(needs, category))
	}
	return out, nil
}

// closest keeps the maxPerSource candidates priced nearest the target, cheapest first.
func closest(list []candidate, target int64) []candidate {
	distance := func(c candidate) int64 {
		d := c.price() - target
		if d < 0 {
			return -d
		}
		return d
	}
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(distance(a) - distance(b))) })
	if len(list) > maxPerSource {
		list = list[:maxPerSource]
	}
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(a.price() - b.price())) })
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
