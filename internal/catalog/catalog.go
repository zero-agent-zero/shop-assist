package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"shop-assist/internal/builder"
)

//go:embed seed.json
var seed []byte

//go:embed presets.json
var presetSeed []byte

type Part struct {
	ID           string           `json:"id"`
	Category     builder.Category `json:"category"`
	Manufacturer string           `json:"manufacturer"`
	Model        string           `json:"model"`
	SourceURL    string           `json:"sourceUrl"`
	Specs        builder.Specs    `json:"specs"`
	// Origin is OriginSeed for curated parts and OriginLearned for parts the
	// app stored from a Digikala product.
	Origin            string     `json:"origin,omitempty"`
	DigikalaProductID int64      `json:"digikalaProductId,omitempty"`
	LearnedAt         *time.Time `json:"learnedAt,omitempty"`
}

const (
	OriginSeed    = "seed"
	OriginLearned = "learned"
)

// Preset is a curated starting build. Clients translate its ID into a name and
// description; parts map each category to a catalog part ID.
type Preset struct {
	ID    string                      `json:"id"`
	Tier  int                         `json:"tier"`
	Parts map[builder.Category]string `json:"parts"`
}

func Load() ([]Part, error) {
	var parts []Part
	if err := json.Unmarshal(seed, &parts); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for i, part := range parts {
		if part.ID == "" || seen[part.ID] {
			return nil, fmt.Errorf("missing or duplicate catalog ID %q", part.ID)
		}
		seen[part.ID] = true
		source, err := url.Parse(part.SourceURL)
		if err != nil || source.Scheme != "https" || source.Hostname() == "" || strings.TrimSpace(part.Manufacturer) == "" || strings.TrimSpace(part.Model) == "" {
			return nil, fmt.Errorf("missing model, manufacturer or HTTPS source for %s", part.ID)
		}
		if err := builder.ValidateSpecs(part.Category, part.Specs); err != nil {
			return nil, fmt.Errorf("catalog part %s: %w", part.ID, err)
		}
		parts[i].Specs = builder.NormalizeSpecs(part.Specs)
		parts[i].Origin = OriginSeed
	}
	return parts, nil
}

// Presets loads the curated builds and verifies every referenced part exists
// in the matching category.
func Presets(parts []Part) ([]Preset, error) {
	var presets []Preset
	if err := json.Unmarshal(presetSeed, &presets); err != nil {
		return nil, err
	}
	byID := make(map[string]Part, len(parts))
	for _, part := range parts {
		byID[part.ID] = part
	}
	for _, preset := range presets {
		for category, id := range preset.Parts {
			if part, ok := byID[id]; !ok || part.Category != category {
				return nil, fmt.Errorf("preset %s: %s is not a %s part", preset.ID, id, category)
			}
		}
	}
	return presets, nil
}

// Selections expands a preset into catalog selections without prices.
func (p Preset) Selections(parts []Part) []builder.Selection {
	byID := make(map[string]Part, len(parts))
	for _, part := range parts {
		byID[part.ID] = part
	}
	var result []builder.Selection
	for _, category := range builder.Categories {
		if part, ok := byID[p.Parts[category]]; ok {
			result = append(result, builder.Selection{Category: category, CatalogID: part.ID, Specs: part.Specs})
		}
	}
	return result
}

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
