package catalog

import (
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func TestSeedIncludesEveryCategory(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	categories := map[builder.Category]bool{}
	for _, part := range parts {
		categories[part.Category] = true
	}
	for _, category := range builder.Categories {
		if !categories[category] {
			t.Errorf("no catalog part for %s", category)
		}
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

// Every curated preset must be a complete build that passes every rule, so a
// customer who starts from one never sees a warning they did not cause.
func TestPresetsAreCompleteAndCompatible(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	presets, err := Presets(parts)
	if err != nil {
		t.Fatal(err)
	}
	if len(presets) < 3 {
		t.Fatalf("only %d presets", len(presets))
	}
	for _, preset := range presets {
		selections := preset.Selections(parts)
		if len(selections) != len(builder.Categories) {
			t.Errorf("%s has %d parts", preset.ID, len(selections))
		}
		for _, check := range builder.CheckCompatibility(selections) {
			if check.Status != builder.StatusMatch {
				t.Errorf("%s: %s is %s (%s vs %s)", preset.ID, check.Rule, check.Status, check.Actual, check.Expected)
			}
		}
	}
}

func TestSuggestRanksPartsAgainstTheBuild(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	board := builder.Selection{Category: builder.Motherboard, CatalogID: "asrock-b650m-pro-rs", Specs: builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "MATX"}}
	got := map[string]string{}
	for _, suggestion := range Suggest(parts, builder.CPU, []builder.Selection{board}) {
		got[suggestion.PartID] = suggestion.Status
	}
	if got["amd-ryzen-5-7600"] != builder.StatusMatch || got["intel-core-i5-14400f"] != builder.StatusMismatch {
		t.Fatalf("cpu suggestions: %v", got)
	}
}

func TestSeedCPUsHaveGraphicsFlag(t *testing.T) {
	parts, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"amd-ryzen-5-7600": true, "amd-ryzen-7-7800x3d": true, "amd-ryzen-5-5600": false, "intel-core-i5-14400f": false}
	for _, part := range parts {
		if part.Origin != OriginSeed {
			t.Errorf("%s origin = %q", part.ID, part.Origin)
		}
		if part.Category != builder.CPU {
			continue
		}
		if part.Specs.IntegratedGraphics == nil {
			t.Errorf("%s has no integratedGraphics flag", part.ID)
			continue
		}
		if w, ok := want[part.ID]; ok && *part.Specs.IntegratedGraphics != w {
			t.Errorf("%s integratedGraphics = %v, want %v", part.ID, *part.Specs.IntegratedGraphics, w)
		}
	}
}
