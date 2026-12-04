package catalog

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"shop-assist/internal/builder"
)

//go:embed seed.json
var seed []byte

type Part struct {
	ID           string           `json:"id"`
	Category     builder.Category `json:"category"`
	Manufacturer string           `json:"manufacturer"`
	Model        string           `json:"model"`
	SourceURL    string           `json:"sourceUrl"`
	Specs        builder.Specs    `json:"specs"`
}

func Load() ([]Part, error) {
	var parts []Part
	if err := json.Unmarshal(seed, &parts); err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	for _, part := range parts {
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
	}
	return parts, nil
}
