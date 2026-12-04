package builder

import (
	"fmt"
	"strings"
	"time"
	"unicode"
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

func knownSocket(socket string) bool {
	switch socket {
	case "AM2", "AM2+", "AM3", "AM3+", "AM4", "AM5", "FM1", "FM2", "FM2+",
		"TR4", "STRX4", "SWRX8", "STR5", "SP3", "SP5", "SP6",
		"LGA775", "LGA1150", "LGA1151", "LGA1155", "LGA1156", "LGA1200",
		"LGA1366", "LGA1700", "LGA1851", "LGA2011", "LGA2011-3", "LGA2066",
		"LGA3647", "LGA4189", "LGA4677":
		return true
	}
	return false
}

func knownMemory(memory string) bool {
	switch memory {
	case "DDR1", "DDR2", "DDR3", "DDR4", "DDR5":
		return true
	}
	return false
}

func NormalizeSpecs(specs Specs) Specs {
	clean := func(value string) string {
		return strings.ToUpper(strings.Join(strings.Fields(value), ""))
	}
	return Specs{Socket: clean(specs.Socket), Memory: clean(specs.Memory)}
}

// ValidateSpecs requires known specification values for curated catalog records.
func ValidateSpecs(category Category, specs Specs) error {
	specs = NormalizeSpecs(specs)
	if err := validateSpecFields(category, specs); err != nil {
		return err
	}
	if specs.Socket != "" && !knownSocket(specs.Socket) {
		return fmt.Errorf("unknown catalog socket %q", specs.Socket)
	}
	if specs.Memory != "" && !knownMemory(specs.Memory) {
		return fmt.Errorf("unknown catalog memory generation %q", specs.Memory)
	}
	return nil
}

func validateSpecFields(category Category, specs Specs) error {
	switch category {
	case CPU, Motherboard, Memory, Graphics, Storage, Power, Case:
	default:
		return fmt.Errorf("unknown category %q", category)
	}
	if specs.Socket != "" && category != CPU && category != Motherboard {
		return fmt.Errorf("unexpected socket field for %s", category)
	}
	if specs.Memory != "" && category != Memory && category != Motherboard {
		return fmt.Errorf("unexpected memory field for %s", category)
	}
	for _, value := range []string{specs.Socket, specs.Memory} {
		if utf8.RuneCountInString(value) > 40 || strings.ContainsFunc(value, unicode.IsControl) {
			return fmt.Errorf("invalid specification for %s", category)
		}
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
		if err := validateSpecFields(selection.Category, selection.Specs); err != nil {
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
