package builder

import "testing"

func TestCompatibility(t *testing.T) {
	for _, tc := range []struct{ name, cpu, board, boardMemory, memory, wantSocket, wantMemory string }{
		{"matching specs", " am5 ", "AM5", "DDR5", "ddr5", "match", "match"},
		{"mismatches", "LGA1155", "AM5", "DDR4", "DDR5", "mismatch", "mismatch"},
		{"unknown custom specs", "", "AM5", "DDR5", "", "insufficient", "insufficient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckCompatibility([]Selection{{Category: CPU, CustomName: "Custom CPU", Specs: Specs{Socket: tc.cpu}}, {Category: Motherboard, Specs: Specs{Socket: tc.board, Memory: tc.boardMemory}}, {Category: Memory, Specs: Specs{Memory: tc.memory}}})
			if len(got) != 2 || got[0].Status != tc.wantSocket || got[1].Status != tc.wantMemory {
				t.Fatalf("unexpected checks: %+v", got)
			}
		})
	}
}

func TestTotalDistinguishesZeroAndMissing(t *testing.T) {
	zero, price := int64(0), int64(1500)
	total, missing := TotalTomans([]Selection{{PriceTomans: &zero}, {PriceTomans: &price}, {}})
	if total != 1500 || missing != 1 {
		t.Fatalf("total %d, missing %d", total, missing)
	}
}

func TestValidateSelections(t *testing.T) {
	tooHigh := int64(1_000_000_000_001)
	for _, selections := range [][]Selection{
		{{Category: "unknown", CustomName: "Item"}},
		{{Category: CPU, CustomName: "One"}, {Category: CPU, CustomName: "Two"}},
		{{Category: CPU, CustomName: "One", PriceTomans: &tooHigh}},
		{{Category: CPU, CustomName: "One", CatalogID: "also-catalog"}},
		{{Category: Storage, CustomName: "One", Specs: Specs{Socket: "AM5"}}},
	} {
		if err := ValidateSelections(selections); err == nil {
			t.Errorf("accepted %+v", selections)
		}
	}
}

func TestUnknownSocketDoesNotCountAsMatch(t *testing.T) {
	for _, socket := range []string{"unknown", "LGA9999"} {
		checks := CheckCompatibility([]Selection{
			{Category: CPU, Specs: Specs{Socket: socket}},
			{Category: Motherboard, Specs: Specs{Socket: socket}},
		})
		if checks[0].Status != "insufficient" {
			t.Errorf("unknown socket %q check = %+v", socket, checks[0])
		}
	}
}
