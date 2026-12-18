package catalog

import (
	"maps"
	"slices"
	"strconv"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// Part is a stored part offered as a catalog entry. Its ID is "p-<PartID>".
type Part struct {
	ID           string           `json:"id"`
	PartID       int64            `json:"partId"`
	Category     builder.Category `json:"category"`
	Manufacturer string           `json:"manufacturer"`
	Model        string           `json:"model"`
	// ModelEn is the English title of the part, when it has one.
	ModelEn   string        `json:"modelEn,omitempty"`
	SourceURL string        `json:"sourceUrl"`
	Specs     builder.Specs `json:"specs"`
	// Ref is the part's best listing: in stock and cheapest first.
	Ref *shop.Ref `json:"ref,omitempty"`
	// Offers is every shop's last known offer of the part, cheapest in-stock first.
	Offers []PartOffer `json:"offers,omitempty"`
	// Image is the product image of the cheapest offer that has one.
	Image        string            `json:"image,omitempty"`
	AIFields     []string          `json:"aiFields,omitempty"`
	FieldSources map[string]string `json:"fieldSources,omitempty"`
}

// PartOffer is one shop's last known price of a part, for comparing shops in a list.
type PartOffer struct {
	Shop string `json:"shop"`
	// Title is the shop's own title; it may name a colour the part's title does not.
	Title       string `json:"title"`
	URL         string `json:"url"`
	PriceTomans *int64 `json:"priceTomans"`
	InStock     bool   `json:"inStock"`
}

// ID returns the catalog ID of a stored part.
func ID(partID int64) string { return "p-" + strconv.FormatInt(partID, 10) }

// Suggestion rates one catalog part against the rest of a build.
type Suggestion struct {
	PartID string          `json:"partId"`
	Status string          `json:"status"`
	Checks []builder.Check `json:"checks"`
}

var statusRank = map[string]int{builder.StatusInsufficient: 1, builder.StatusMatch: 2, builder.StatusWarning: 3, builder.StatusMismatch: 4}

// Suggest evaluates every part in category as if it replaced that category's
// selection. Status is the worst rule result that the candidate takes part in,
// and empty while the build has no part to check it against. A rule that waits
// for a part not chosen yet does not count.
func Suggest(parts []Part, category builder.Category, selections []builder.Selection) []Suggestion {
	base := make([]builder.Selection, 0, len(selections))
	for _, selection := range selections {
		if selection.Category != category {
			base = append(base, selection)
		}
	}
	// Only rules whose other parts are chosen say anything about a candidate.
	present := map[builder.Category]bool{category: true}
	for _, s := range base {
		present[s.Category] = true
	}
	ready := map[string]bool{}
	for rule := range builder.RuleCategories {
		ready[rule] = builder.RuleInvolves(rule, category) && builder.RuleReady(rule, present)
	}
	against := slices.Contains(slices.Collect(maps.Values(ready)), true)
	result := make([]Suggestion, 0)
	for _, part := range parts {
		if part.Category != category {
			continue
		}
		candidate := append(append([]builder.Selection(nil), base...), builder.Selection{Category: category, CatalogID: part.ID, Specs: part.Specs})
		checks := builder.CheckCompatibility(candidate)
		status := ""
		if against {
			status = builder.StatusInsufficient
		}
		for _, check := range checks {
			if ready[check.Rule] && statusRank[check.Status] > statusRank[status] {
				status = check.Status
			}
		}
		result = append(result, Suggestion{PartID: part.ID, Status: status, Checks: checks})
	}
	return result
}
