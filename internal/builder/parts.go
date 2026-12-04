package builder

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Category string

const (
	CPU            Category = "cpu"
	Motherboard    Category = "motherboard"
	Memory         Category = "memory"
	Graphics       Category = "graphics"
	Storage        Category = "storage"
	Power          Category = "power"
	Case           Category = "case"
	MaxPriceTomans          = 1_000_000_000_000
)

type Specs struct {
	Socket string `json:"socket,omitempty"`
	Memory string `json:"memory,omitempty"`
}

type Selection struct {
	Category       Category   `json:"category"`
	CatalogID      string     `json:"catalogId,omitempty"`
	CustomName     string     `json:"customName,omitempty"`
	Specs          Specs      `json:"specs"`
	PriceTomans    *int64     `json:"priceTomans"`
	PriceUpdatedAt *time.Time `json:"priceUpdatedAt,omitempty"`
}

var socketPattern = regexp.MustCompile(`^(?:AM[2-9]\+?|FM[12]\+?|LGA[0-9]{3,4}|TR4|STRX4|STR5)$`)
var memoryPattern = regexp.MustCompile(`^DDR[1-6]$`)

func NormalizeSpecs(specs Specs) Specs {
	clean := func(value string) string {
		return strings.ToUpper(strings.Join(strings.Fields(value), ""))
	}
	return Specs{Socket: clean(specs.Socket), Memory: clean(specs.Memory)}
}

func ValidateSpecs(category Category, specs Specs) error {
	specs = NormalizeSpecs(specs)
	switch category {
	case CPU, Motherboard, Memory, Graphics, Storage, Power, Case:
	default:
		return fmt.Errorf("unknown category %q", category)
	}
	if specs.Socket != "" && ((category != CPU && category != Motherboard) || !socketPattern.MatchString(specs.Socket)) {
		return fmt.Errorf("invalid socket for %s", category)
	}
	if specs.Memory != "" && ((category != Memory && category != Motherboard) || !memoryPattern.MatchString(specs.Memory)) {
		return fmt.Errorf("invalid memory generation for %s", category)
	}
	return nil
}

func ValidateSelections(selections []Selection) error {
	seen := make(map[Category]bool)
	for _, selection := range selections {
		if seen[selection.Category] {
			return fmt.Errorf("duplicate category %q", selection.Category)
		}
		seen[selection.Category] = true
		if err := ValidateSpecs(selection.Category, selection.Specs); err != nil {
			return err
		}
		name := strings.TrimSpace(selection.CustomName)
		if (selection.CatalogID == "") == (name == "") || utf8.RuneCountInString(name) > 160 {
			return fmt.Errorf("provide one catalog ID or a custom name of at most 160 characters")
		}
		if selection.PriceTomans != nil && (*selection.PriceTomans < 0 || *selection.PriceTomans > MaxPriceTomans) {
			return fmt.Errorf("price must be between zero and %d tomans", MaxPriceTomans)
		}
	}
	return nil
}

func TotalTomans(selections []Selection) (total int64, missing int) {
	for _, selection := range selections {
		if selection.PriceTomans == nil {
			missing++
		} else {
			total += *selection.PriceTomans
		}
	}
	return total, missing
}
