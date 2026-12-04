package catalog

import "testing"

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
