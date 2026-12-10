package interview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
)

const (
	maxPerSource  = 5  // candidates per source (catalog, Digikala) per category
	maxMatchParts = 12 // Digikala searches for matching per suggest
	noMatchTTL    = 24 * time.Hour
	maxTitleRunes = 100
)

// candidate is one part the AI may pick: a priced catalog part or a Digikala
// search result.
type candidate struct {
	id       string // "c:<partId>" or "d:<productId>"
	category builder.Category
	part     *catalog.Part // nil for a Digikala search result
	product  pricing.Product
}

func (c candidate) title() string {
	if c.part != nil {
		return strings.TrimSpace(c.part.Manufacturer + " " + c.part.Model)
	}
	return strings.TrimSpace(c.product.Title)
}

func (c candidate) price() int64 { return *c.product.PriceTomans }

func findCandidate(list []candidate, id string) (candidate, bool) {
	i := slices.IndexFunc(list, func(c candidate) bool { return c.id == id })
	if i < 0 {
		return candidate{}, false
	}
	return list[i], true
}

func sellable(p pricing.Product) bool {
	return p.InStock && p.PriceTomans != nil && *p.PriceTomans > 0 && *p.PriceTomans <= builder.MaxPriceTomans &&
		strings.TrimSpace(p.Title) != ""
}

func targetTomans(needs Needs, category builder.Category) int64 {
	return int64(needs.Parts[category].Share * float64(needs.BudgetTomans))
}

func unavailable(what string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, what, err)
}

// candidates matches unmatched catalog parts, prices catalog parts and fills
// thin categories from a Digikala search. Every needed category gets at
// least one candidate, or the suggestion is unavailable. Candidates are not
// pre-filtered by known specs: nothing is fixed before the single pick, so
// compatibility is enforced after it, with one retry.
func (s *Suggester) candidates(ctx context.Context, needs Needs, calls *aiBudget) (map[builder.Category][]candidate, error) {
	parts, err := s.o.Catalog.Catalog(ctx)
	if err != nil {
		return nil, unavailable("catalog", err)
	}
	if err := s.match(ctx, parts, needs, calls); err != nil {
		return nil, err
	}
	taken := map[int64]bool{}
	for _, p := range parts {
		if p.DigikalaProductID != 0 {
			taken[p.DigikalaProductID] = true
		}
	}
	out := map[builder.Category][]candidate{}
	for _, category := range builder.Categories {
		need, ok := needs.Parts[category]
		if !ok {
			continue
		}
		target := targetTomans(needs, category)
		brand := brandFor(needs, category)
		var list []candidate
		for i := range parts {
			part := &parts[i]
			if part.Category != category || part.DigikalaProductID == 0 {
				continue
			}
			product, err := s.o.Prices.Product(ctx, part.DigikalaProductID)
			if errors.Is(err, pricing.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, unavailable("digikala product", err)
			}
			product.ID = part.DigikalaProductID
			if sellable(product) && matchesBrand(category, brand, part.Manufacturer+" "+part.Model) {
				list = append(list, candidate{id: "c:" + part.ID, category: category, part: part, product: product})
			}
		}
		list = closest(list, target)
		within := 0
		for _, c := range list {
			if c.price() <= 2*target {
				within++
			}
		}
		if within < 2 {
			found, err := s.o.Prices.Search(ctx, brandQuery(category, need.Query, brand))
			if err != nil {
				return nil, unavailable("digikala search", err)
			}
			added := 0
			for _, product := range found {
				id := "d:" + strconv.FormatInt(product.ID, 10)
				if added == maxPerSource {
					break
				}
				if product.ID <= 0 || taken[product.ID] || !sellable(product) || !matchesBrand(category, brand, product.Title) {
					continue
				}
				if _, dup := findCandidate(list, id); dup {
					continue
				}
				list = append(list, candidate{id: id, category: category, product: product})
				added++
			}
		}
		if len(list) == 0 && brand != "" {
			return nil, fmt.Errorf("%w: no %s %s candidates", ErrBrandUnavailable, brand, category)
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("%w: no %s candidates", ErrUnavailable, category)
		}
		out[category] = list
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

type matchItem struct {
	part    *catalog.Part
	results []pricing.Product
}

const matchPrompt = `Step: match
You match PC parts from our catalog to Digikala search results.
For each part, choose the result that is exactly the same product: same manufacturer and same model. A different model, a bundle, another capacity or another size is not the same product.
Reply with one JSON object only, no prose: {"matches": {"<partId>": <productId> or null}}
`

// match searches Digikala for catalog parts without a product in the needed
// categories and asks the AI once which result, if any, is the same product.
// Matches are stored and set on parts. Only ids offered for that part count.
func (s *Suggester) match(ctx context.Context, parts []catalog.Part, needs Needs, calls *aiBudget) error {
	var items []matchItem
	searched := 0
	for _, category := range builder.Categories {
		if _, ok := needs.Parts[category]; !ok {
			continue
		}
		for i := range parts {
			part := &parts[i]
			if part.Category != category || part.DigikalaProductID != 0 || searched == maxMatchParts || s.knownNoMatch(part.ID) {
				continue
			}
			searched++
			found, err := s.o.Prices.Search(ctx, strings.TrimSpace(part.Manufacturer+" "+part.Model))
			if err != nil {
				return unavailable("digikala search", err)
			}
			if len(found) > maxPerSource {
				found = found[:maxPerSource]
			}
			if len(found) == 0 {
				s.rememberNoMatch(part.ID)
				continue
			}
			items = append(items, matchItem{part, found})
		}
	}
	if len(items) == 0 {
		return nil
	}

	type result struct {
		ProductID int64  `json:"productId"`
		Title     string `json:"title"`
	}
	type entry struct {
		PartID   string           `json:"partId"`
		Category builder.Category `json:"category"`
		Name     string           `json:"name"`
		Results  []result         `json:"results"`
	}
	payload := make([]entry, 0, len(items))
	for _, item := range items {
		e := entry{PartID: item.part.ID, Category: item.part.Category,
			Name: truncateRunes(item.part.Manufacturer+" "+item.part.Model, maxTitleRunes)}
		for _, p := range item.results {
			e.Results = append(e.Results, result{p.ID, truncateRunes(p.Title, maxTitleRunes)})
		}
		payload = append(payload, e)
	}
	raw, _ := json.Marshal(payload)
	reply, err := s.chat(ctx, calls, []llm.Message{
		{Role: "system", Content: matchPrompt},
		{Role: "user", Content: string(raw)},
	})
	if errors.Is(err, errCapped) {
		return nil
	}
	if err != nil {
		return err
	}
	obj, ok := specread.FirstObject(reply)
	var matches map[string]json.RawMessage
	if !ok || json.Unmarshal(obj["matches"], &matches) != nil {
		log.Printf("interview: unusable match reply")
		return nil
	}
	for _, item := range items {
		raw, answered := matches[item.part.ID]
		if answered && string(raw) == "null" {
			s.rememberNoMatch(item.part.ID)
			continue
		}
		var id int64
		if json.Unmarshal(raw, &id) != nil || id <= 0 ||
			!slices.ContainsFunc(item.results, func(p pricing.Product) bool { return p.ID == id }) {
			continue
		}
		stored, err := s.o.Catalog.MatchCatalogPart(ctx, item.part.ID, id)
		if err != nil {
			log.Printf("interview: store match for part %s: %v", item.part.ID, err)
			continue
		}
		if stored {
			item.part.DigikalaProductID = id
		}
	}
	return nil
}

// knownNoMatch reports whether a part recently had no Digikala match.
func (s *Suggester) knownNoMatch(partID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	until, ok := s.noMatch[partID]
	if ok && !s.o.Now().Before(until) {
		delete(s.noMatch, partID)
		return false
	}
	return ok
}

// rememberNoMatch skips matching a part for noMatchTTL: the AI said none of
// its results is the same product, or the search found nothing.
func (s *Suggester) rememberNoMatch(partID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noMatch[partID] = s.o.Now().Add(noMatchTTL)
}
