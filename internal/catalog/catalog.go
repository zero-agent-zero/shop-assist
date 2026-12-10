package catalog

import (
	"time"

	"shop-assist/internal/builder"
)

type Part struct {
	ID           string           `json:"id"`
	Category     builder.Category `json:"category"`
	Manufacturer string           `json:"manufacturer"`
	Model        string           `json:"model"`
	// ModelEn is the English title of an observed Digikala part, when it has one.
	ModelEn           string            `json:"modelEn,omitempty"`
	SourceURL         string            `json:"sourceUrl"`
	Specs             builder.Specs     `json:"specs"`
	Origin            string            `json:"origin,omitempty"`
	DigikalaProductID int64             `json:"digikalaProductId,omitempty"`
	LearnedAt         *time.Time        `json:"learnedAt,omitempty"`
	AIFields          []string          `json:"aiFields,omitempty"`
	FieldSources      map[string]string `json:"fieldSources,omitempty"`
}

const (
	OriginSeed    = "seed"
	OriginRetired = "retired"
	OriginLearned = "learned"
)

// Suggestion rates one catalog part against the rest of a build.
type Suggestion struct {
	PartID string          `json:"partId"`
	Status string          `json:"status"`
	Checks []builder.Check `json:"checks"`
}

var statusRank = map[string]int{builder.StatusInsufficient: 0, builder.StatusMatch: 1, builder.StatusWarning: 2, builder.StatusMismatch: 3}

// Suggest evaluates every part in category as if it replaced that category's
// selection. Status is the worst rule result that the candidate takes part in.
func Suggest(parts []Part, category builder.Category, selections []builder.Selection) []Suggestion {
	base := make([]builder.Selection, 0, len(selections))
	for _, selection := range selections {
		if selection.Category != category {
			base = append(base, selection)
		}
	}
	result := make([]Suggestion, 0)
	for _, part := range parts {
		if part.Category != category {
			continue
		}
		candidate := append(append([]builder.Selection(nil), base...), builder.Selection{Category: category, CatalogID: part.ID, Specs: part.Specs})
		checks := builder.CheckCompatibility(candidate)
		status := builder.StatusInsufficient
		for _, check := range checks {
			if builder.RuleInvolves(check.Rule, category) && statusRank[check.Status] > statusRank[status] {
				status = check.Status
			}
		}
		result = append(result, Suggestion{PartID: part.ID, Status: status, Checks: checks})
	}
	return result
}
