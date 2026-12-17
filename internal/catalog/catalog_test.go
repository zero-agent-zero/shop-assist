package catalog

import (
	"testing"

	"shop-assist/internal/builder"
)

func TestSuggestRanksPartsAgainstTheBuild(t *testing.T) {
	parts := []Part{
		{ID: "amd-ryzen-5-7600", Category: builder.CPU, Specs: builder.Specs{Socket: "AM5"}},
		{ID: "intel-core-i5-14400f", Category: builder.CPU, Specs: builder.Specs{Socket: "LGA1700"}},
	}
	board := builder.Selection{Category: builder.Motherboard, CatalogID: "asrock-b650m-pro-rs", Specs: builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "MATX"}}
	got := map[string]string{}
	for _, suggestion := range Suggest(parts, builder.CPU, []builder.Selection{board}) {
		got[suggestion.PartID] = suggestion.Status
	}
	if got["amd-ryzen-5-7600"] != builder.StatusMatch || got["intel-core-i5-14400f"] != builder.StatusMismatch {
		t.Fatalf("cpu suggestions: %v", got)
	}
	// Nothing to check a CPU against: no status, not a lack of information.
	for _, selections := range [][]builder.Selection{nil, {{Category: builder.Case}}, {{Category: builder.CPU}}} {
		if s := Suggest(parts, builder.CPU, selections); len(s) != 2 || s[0].Status != "" {
			t.Fatalf("against %+v: %+v", selections, s)
		}
	}
	if s := Suggest([]Part{{ID: "unread", Category: builder.CPU}}, builder.CPU, []builder.Selection{board}); s[0].Status != builder.StatusInsufficient {
		t.Fatalf("unread part: %+v", s)
	}
}
