package builder

import "testing"

func statusOf(checks []Check, rule string) string {
	for _, check := range checks {
		if check.Rule == rule {
			return check.Status
		}
	}
	return "missing"
}

func TestCompatibility(t *testing.T) {
	for _, tc := range []struct{ name, cpu, board, boardMemory, memory, wantSocket, wantMemory string }{
		{"matching specs", " am5 ", "AM5", "DDR5", "ddr5", StatusMatch, StatusMatch},
		{"mismatches", "LGA1155", "AM5", "DDR4", "DDR5", StatusMismatch, StatusMismatch},
		{"unknown custom specs", "", "AM5", "DDR5", "", StatusInsufficient, StatusInsufficient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckCompatibility([]Selection{
				{Category: CPU, CustomName: "Custom CPU", Specs: Specs{Socket: tc.cpu}},
				{Category: Motherboard, Specs: Specs{Socket: tc.board, Memory: tc.boardMemory}},
				{Category: Memory, Specs: Specs{Memory: tc.memory}},
			})
			if statusOf(got, RuleCPUSocket) != tc.wantSocket || statusOf(got, RuleMemoryGeneration) != tc.wantMemory {
				t.Fatalf("unexpected checks: %+v", got)
			}
		})
	}
}

func TestEveryRuleIsReportedForAnEmptyBuild(t *testing.T) {
	checks := CheckCompatibility(nil)
	if len(checks) != 5 {
		t.Fatalf("got %d checks", len(checks))
	}
	for _, check := range checks {
		if check.Status != StatusInsufficient {
			t.Errorf("%s = %s", check.Rule, check.Status)
		}
	}
}

func TestCaseFormFactor(t *testing.T) {
	for _, tc := range []struct{ board, want string }{{"Micro-ATX", StatusMatch}, {"ATX", StatusMismatch}, {"", StatusInsufficient}} {
		checks := CheckCompatibility([]Selection{
			{Category: Motherboard, Specs: Specs{FormFactor: tc.board}},
			{Category: Case, Specs: Specs{FormFactors: []string{"mini-itx", "mATX"}}},
		})
		if got := statusOf(checks, RuleCaseFormFactor); got != tc.want {
			t.Errorf("board %q: %s, want %s", tc.board, got, tc.want)
		}
	}
}

func TestCoolerSocketFallsBackToMotherboard(t *testing.T) {
	cooler := Selection{Category: Cooler, Specs: Specs{Sockets: []string{"AM4", "LGA1700"}}}
	checks := CheckCompatibility([]Selection{cooler, {Category: Motherboard, Specs: Specs{Socket: "AM5"}}})
	if got := statusOf(checks, RuleCoolerSocket); got != StatusMismatch {
		t.Fatalf("AM5 board with AM4 cooler: %s", got)
	}
	checks = CheckCompatibility([]Selection{cooler, {Category: CPU, Specs: Specs{Socket: "LGA1700"}}})
	if got := statusOf(checks, RuleCoolerSocket); got != StatusMatch {
		t.Fatalf("LGA1700 CPU: %s", got)
	}
}

func TestPowerSupplyHeadroom(t *testing.T) {
	build := func(psu int) []Selection {
		return []Selection{
			{Category: CPU, Specs: Specs{PowerWatts: 162}},
			{Category: Graphics, Specs: Specs{PowerWatts: 263}},
			{Category: Power, Specs: Specs{Wattage: psu}},
		}
	}
	estimate := EstimatePower(build(0))
	if estimate == nil || estimate.EstimatedWatts != 505 || estimate.RecommendedWatts != 700 {
		t.Fatalf("estimate %+v", estimate)
	}
	for psu, want := range map[int]string{450: StatusMismatch, 650: StatusWarning, 850: StatusMatch, 0: StatusInsufficient} {
		if got := statusOf(CheckCompatibility(build(psu)), RulePowerSupply); got != want {
			t.Errorf("%dW: %s, want %s", psu, got, want)
		}
	}
	if EstimatePower([]Selection{{Category: CPU, Specs: Specs{PowerWatts: 88}}, {Category: Graphics, CustomName: "GPU"}}) != nil {
		t.Error("a graphics card without a power figure should make the estimate unknown")
	}
	if got := EstimatePower([]Selection{{Category: CPU, Specs: Specs{PowerWatts: 88}}}); got == nil || got.EstimatedWatts != 168 {
		t.Errorf("integrated graphics estimate %+v", got)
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
		{{Category: Case, CustomName: "One", Specs: Specs{Wattage: 500}}},
		{{Category: Power, CustomName: "One", Specs: Specs{Wattage: -1}}},
	} {
		if err := ValidateSelections(selections); err == nil {
			t.Errorf("accepted %+v", selections)
		}
	}
	if err := ValidateSelections([]Selection{{Category: Cooler, CustomName: "Tower", Specs: Specs{Sockets: []string{"AM5"}}}}); err != nil {
		t.Errorf("rejected a valid cooler: %v", err)
	}
}

func TestUnknownSocketDoesNotCountAsMatch(t *testing.T) {
	for _, socket := range []string{"unknown", "LGA9999"} {
		checks := CheckCompatibility([]Selection{
			{Category: CPU, Specs: Specs{Socket: socket}},
			{Category: Motherboard, Specs: Specs{Socket: socket}},
		})
		if statusOf(checks, RuleCPUSocket) != StatusInsufficient {
			t.Errorf("unknown socket %q check = %+v", socket, checks[0])
		}
	}
}
