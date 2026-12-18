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
	// Production, 2026-12-18: with a CPU chosen, every graphics card said there
	// was not enough information: the power check waited for a power supply.
	cards := []Part{{ID: "rtx-4060", Category: builder.Graphics, Specs: builder.Specs{PowerWatts: 115}}}
	cpu := builder.Selection{Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88}}
	if s := Suggest(cards, builder.Graphics, []builder.Selection{board, cpu}); s[0].Status != "" {
		t.Fatalf("card before a power supply: %+v", s[0])
	}
	psu := builder.Selection{Category: builder.Power, Specs: builder.Specs{Wattage: 650}}
	if s := Suggest(cards, builder.Graphics, []builder.Selection{board, cpu, psu}); s[0].Status != builder.StatusMatch {
		t.Fatalf("card with a power supply: %+v", s[0])
	}
	if s := Suggest([]Part{{ID: "unknown", Category: builder.Graphics}}, builder.Graphics, []builder.Selection{cpu, psu}); s[0].Status != builder.StatusInsufficient {
		t.Fatalf("card with no power figure: %+v", s[0])
	}
	// A cooler is checked against the board's socket before a CPU is chosen.
	coolers := []Part{{ID: "ag400", Category: builder.Cooler, Specs: builder.Specs{Sockets: []string{"LGA1700"}}}}
	if s := Suggest(coolers, builder.Cooler, []builder.Selection{board}); s[0].Status != builder.StatusMismatch {
		t.Fatalf("cooler against the board: %+v", s[0])
	}
	if s := Suggest([]Part{{ID: "unread", Category: builder.CPU}}, builder.CPU, []builder.Selection{board}); s[0].Status != builder.StatusInsufficient {
		t.Fatalf("unread part: %+v", s)
	}
}
