package builder

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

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
	if len(checks) != 7 {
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

func TestBreakdownSplitsBySource(t *testing.T) {
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	older := at.Add(-time.Hour)
	p := func(v int64) *int64 { return &v }
	got := Breakdown([]Selection{
		{Category: CPU, PriceTomans: p(9_800_000), PriceSource: PriceDigikala, Digikala: &DigikalaQuote{FetchedAt: at}},
		{Category: Graphics, PriceTomans: p(30_000_000), PriceSource: PriceDigikala, Digikala: &DigikalaQuote{FetchedAt: older}},
		{Category: Case, PriceTomans: p(4_200_000)},
		{Category: Memory, PriceTomans: p(0), PriceSource: PriceManual},
		{Category: Power},
		{Category: Storage, PriceSource: PriceDigikala, Digikala: &DigikalaQuote{FetchedAt: older.Add(-time.Hour)}},
	})
	if got.ManualTomans != 4_200_000 || got.ManualCount != 2 || got.DigikalaTomans != 39_800_000 || got.DigikalaCount != 2 {
		t.Fatalf("unexpected breakdown %+v", got)
	}
	if got.OldestDigikalaAt == nil || !got.OldestDigikalaAt.Equal(older) {
		t.Fatalf("oldest = %v, want %v", got.OldestDigikalaAt, older)
	}
	if empty := Breakdown(nil); empty.OldestDigikalaAt != nil {
		t.Fatalf("empty breakdown should have no oldest time: %+v", empty)
	}
}

func TestValidateSelectionsPriceSource(t *testing.T) {
	if err := ValidateSelections([]Selection{{Category: Case, CustomName: "x", PriceSource: "torob"}}); err == nil {
		t.Fatal("unknown price source accepted")
	}
	if err := ValidateSelections([]Selection{{Category: Case, CustomName: "x", PriceSource: PriceDigikala}}); err == nil {
		t.Fatal("digikala source without snapshot accepted")
	}
	for _, sel := range []Selection{
		{Category: Case, CustomName: "x"},
		{Category: Case, CustomName: "x", PriceSource: PriceManual},
		{Category: Case, CustomName: "x", PriceSource: PriceDigikala, Digikala: &DigikalaQuote{}},
	} {
		if err := ValidateSelections([]Selection{sel}); err != nil {
			t.Fatalf("%q rejected: %v", sel.PriceSource, err)
		}
	}
}

func TestReviewSelectionsIncludesPriceBreakdown(t *testing.T) {
	price := int64(4_200_000)
	review := ReviewSelections([]Selection{{Category: Case, PriceTomans: &price}})
	if review.Prices.ManualCount != 1 || review.Prices.ManualTomans != price {
		t.Fatalf("unexpected prices %+v", review.Prices)
	}
}

func TestCategoryFieldsMatchTheForm(t *testing.T) {
	want := map[Category][]string{
		CPU:         {"socket", "powerWatts"},
		Motherboard: {"socket", "memory", "formFactor", "memorySlots", "m2Slots"},
		Memory:      {"memory", "stickGB", "sticks"},
		Case:        {"formFactors"},
		Cooler:      {"sockets"},
		Graphics:    {"powerWatts"},
		Power:       {"wattage"},
		Storage:     {"driveType", "capacityGB"},
	}
	for category, fields := range want {
		if got := CategoryFields(category); !reflect.DeepEqual(got, fields) {
			t.Errorf("%s: got %v, want %v", category, got, fields)
		}
	}
}

func TestKnownSpecsDropsUnknownValues(t *testing.T) {
	cases := []struct {
		name     string
		category Category
		in, want Specs
	}{
		{"cpu keeps its own fields", CPU, Specs{Socket: "Socket AM5", PowerWatts: 88, Wattage: 650, Memory: "DDR5"}, Specs{Socket: "AM5", PowerWatts: 88}},
		{"cpu unknown values", CPU, Specs{Socket: "AM9", PowerWatts: 9000}, Specs{}},
		{"cooler list entries", Cooler, Specs{Sockets: []string{"am5", "LGA 1700", "XYZ"}}, Specs{Sockets: []string{"AM5", "LGA1700"}}},
		{"motherboard aliases", Motherboard, Specs{FormFactor: "Micro-ATX", Memory: "ddr5"}, Specs{FormFactor: "MATX", Memory: "DDR5"}},
		{"power zero", Power, Specs{Wattage: 0}, Specs{}},
		{"power too high", Power, Specs{Wattage: 6000}, Specs{}},
		{"case form factors", Case, Specs{FormFactors: []string{"ATX", "bogus"}}, Specs{FormFactors: []string{"ATX"}}},
	}
	for _, c := range cases {
		if got := KnownSpecs(c.category, c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestKeepAIFields(t *testing.T) {
	specs := Specs{Socket: "AM5", PowerWatts: 88}
	if got := KeepAIFields(specs, []string{"powerWatts", "socket", "socket", "wattage", "bogus"}); !reflect.DeepEqual(got, []string{"socket", "powerWatts"}) {
		t.Errorf("got %v", got)
	}
	if got := KeepAIFields(specs, nil); got != nil {
		t.Errorf("got %v", got)
	}
	if got := KeepAIFields(Specs{}, []string{"socket"}); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestValidateSelectionsRejectsTooManyAIFields(t *testing.T) {
	base := Selection{Category: CPU, CustomName: "One"}
	tooMany := base
	tooMany.AIFields = append(slices.Clone(specFieldNames), "socket")
	unknown := base
	unknown.AIFields = []string{"bogus"}
	for _, selection := range []Selection{tooMany, unknown} {
		if err := ValidateSelections([]Selection{selection}); err == nil {
			t.Errorf("accepted %v", selection.AIFields)
		}
	}
	ok := base
	ok.AIFields = []string{"socket"}
	if err := ValidateSelections([]Selection{ok}); err != nil {
		t.Errorf("rejected valid aiFields: %v", err)
	}
}

func boolPtr(v bool) *bool { return &v }

func TestIntegratedGraphicsOnlyForCPU(t *testing.T) {
	if err := ValidateSpecs(CPU, Specs{IntegratedGraphics: boolPtr(true)}); err != nil {
		t.Fatalf("cpu integratedGraphics rejected: %v", err)
	}
	err := ValidateSpecs(Graphics, Specs{IntegratedGraphics: boolPtr(true)})
	if err == nil || !strings.Contains(err.Error(), "unexpected integratedGraphics") {
		t.Fatalf("graphics error = %v", err)
	}
}

func TestKnownSpecsKeepsIntegratedGraphics(t *testing.T) {
	got := KnownSpecs(CPU, Specs{Socket: "AM5", IntegratedGraphics: boolPtr(false)}).IntegratedGraphics
	if got == nil || *got {
		t.Fatalf("cpu flag = %v, want non-nil false", got)
	}
	if KnownSpecs(Motherboard, Specs{Socket: "AM5", IntegratedGraphics: boolPtr(false)}).IntegratedGraphics != nil {
		t.Fatal("motherboard kept integratedGraphics")
	}
}

func TestIntegratedGraphicsIsNotAnAIField(t *testing.T) {
	if slices.Contains(CategoryFields(CPU), "integratedGraphics") {
		t.Fatal("integratedGraphics must not be a form/AI field")
	}
}

func custom(category Category) Selection {
	return Selection{Category: category, CustomName: "x"}
}

func withQty(s Selection, quantity int) Selection { s.Quantity = quantity; return s }

func priced(s Selection, tomans int64) Selection { s.PriceTomans = &tomans; return s }

func digikalaPriced(s Selection, tomans int64) Selection {
	s = priced(s, tomans)
	s.PriceSource = PriceDigikala
	s.Digikala = &DigikalaQuote{ProductID: 1, PriceTomans: &tomans, FetchedAt: time.Now()}
	return s
}

func TestValidateAllowsDrivesAndMemoryCount(t *testing.T) {
	ok := []Selection{custom(Storage), custom(Storage), custom(Storage), custom(Storage), withQty(custom(Memory), 4)}
	if err := ValidateSelections(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]Selection{
		"five drives":   {custom(Storage), custom(Storage), custom(Storage), custom(Storage), custom(Storage)},
		"two cpus":      {custom(CPU), custom(CPU)},
		"memory 5":      {withQty(custom(Memory), 5)},
		"memory -1":     {withQty(custom(Memory), -1)},
		"storage qty 2": {withQty(custom(Storage), 2)},
		"cpu qty 2":     {withQty(custom(CPU), 2)},
	} {
		if ValidateSelections(bad) == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestTotalsMultiplyByQuantity(t *testing.T) {
	sels := []Selection{priced(withQty(custom(Memory), 2), 8_000_000), priced(custom(Storage), 5_000_000), priced(custom(Storage), 3_000_000), custom(Case)}
	total, missing := TotalTomans(sels)
	if total != 24_000_000 || missing != 1 {
		t.Fatalf("total %d missing %d", total, missing)
	}
}

func TestBreakdownUsesLineTotals(t *testing.T) {
	// memory × 2 from Digikala at 8M, one manual drive at 5M
	b := Breakdown([]Selection{digikalaPriced(withQty(custom(Memory), 2), 8_000_000), priced(custom(Storage), 5_000_000)})
	if b.DigikalaTomans != 16_000_000 || b.DigikalaCount != 1 || b.ManualTomans != 5_000_000 || b.ManualCount != 1 {
		t.Fatalf("%+v", b)
	}
}
