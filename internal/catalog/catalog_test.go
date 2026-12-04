package catalog

import (
	"strings"
	"testing"
)

func TestSeedIncludesEveryCategory(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	categories := map[string]bool{}
	for _, part := range parts {
		categories[string(part.Category)] = true
	}
	if len(categories) != 7 {
		t.Fatalf("found %d categories", len(categories))
	}
}

func TestStorageSeedIdentifiesCapacityAndSKU(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if part.ID == "wd-black-sn850x" && strings.Contains(part.Model, "1TB") && strings.Contains(part.Model, "WDS100T2X0E") {
			return
		}
	}
	t.Fatal("the WD_BLACK SN850X stable ID should identify the exact 1 TB SKU")
}
