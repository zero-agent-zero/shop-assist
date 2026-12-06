package builder

import (
	"slices"
	"strconv"
	"strings"
)

// Check statuses. "warning" means the parts work together with little margin.
const (
	StatusMatch        = "match"
	StatusWarning      = "warning"
	StatusMismatch     = "mismatch"
	StatusInsufficient = "insufficient"
)

// Rule identifiers, also used as translation keys by clients.
const (
	RuleCPUSocket        = "cpu_socket"
	RuleMemoryGeneration = "memory_generation"
	RuleCaseFormFactor   = "case_form_factor"
	RuleCoolerSocket     = "cooler_socket"
	RulePowerSupply      = "power_supply"
)

// BaseSystemWatts covers the motherboard, memory, storage and fans.
const BaseSystemWatts = 80

type Check struct {
	Rule     string `json:"rule"`
	Status   string `json:"status"`
	Actual   string `json:"actual,omitempty"`
	Expected string `json:"expected,omitempty"`
}

type PowerEstimate struct {
	EstimatedWatts   int `json:"estimatedWatts"`
	RecommendedWatts int `json:"recommendedWatts"`
}

type Review struct {
	Checks        []Check        `json:"checks"`
	TotalTomans   int64          `json:"totalTomans"`
	MissingPrices int            `json:"missingPrices"`
	Power         *PowerEstimate `json:"power,omitempty"`
	Prices        PriceBreakdown `json:"prices"`
}

func ReviewSelections(selections []Selection) Review {
	total, missing := TotalTomans(selections)
	return Review{
		Checks:        CheckCompatibility(selections),
		TotalTomans:   total,
		MissingPrices: missing,
		Power:         EstimatePower(selections),
		Prices:        Breakdown(selections),
	}
}

func specsByCategory(selections []Selection) (map[Category]Specs, map[Category]bool) {
	specs := make(map[Category]Specs, len(selections))
	present := make(map[Category]bool, len(selections))
	for _, selection := range selections {
		specs[selection.Category] = NormalizeSpecs(selection.Specs)
		present[selection.Category] = true
	}
	return specs, present
}

func CheckCompatibility(selections []Selection) []Check {
	specs, _ := specsByCategory(selections)
	board := specs[Motherboard]
	cpuSocket := specs[CPU].Socket
	if !knownSocket(cpuSocket) {
		cpuSocket = board.Socket
	}
	return []Check{
		compare(RuleCPUSocket, specs[CPU].Socket, board.Socket, knownSocket),
		compare(RuleMemoryGeneration, specs[Memory].Memory, board.Memory, knownMemory),
		contains(RuleCaseFormFactor, board.FormFactor, specs[Case].FormFactors, knownFormFactor),
		contains(RuleCoolerSocket, cpuSocket, specs[Cooler].Sockets, knownSocket),
		powerCheck(selections),
	}
}

func compare(rule, actual, expected string, valid func(string) bool) Check {
	check := Check{Rule: rule, Status: StatusInsufficient, Actual: actual, Expected: expected}
	if valid(actual) && valid(expected) {
		check.Status = StatusMismatch
		if actual == expected {
			check.Status = StatusMatch
		}
	}
	return check
}

func contains(rule, actual string, supported []string, valid func(string) bool) Check {
	known := slices.DeleteFunc(slices.Clone(supported), func(value string) bool { return !valid(value) })
	check := Check{Rule: rule, Status: StatusInsufficient, Actual: actual, Expected: strings.Join(known, " / ")}
	if valid(actual) && len(known) > 0 {
		check.Status = StatusMismatch
		if slices.Contains(known, actual) {
			check.Status = StatusMatch
		}
	}
	return check
}

// EstimatePower sums peak CPU package power, graphics board power and a base
// allowance. It returns nil until the CPU power is known, and while a selected
// graphics card has no power figure.
func EstimatePower(selections []Selection) *PowerEstimate {
	specs, present := specsByCategory(selections)
	if specs[CPU].PowerWatts <= 0 || (present[Graphics] && specs[Graphics].PowerWatts <= 0) {
		return nil
	}
	estimate := specs[CPU].PowerWatts + specs[Graphics].PowerWatts + BaseSystemWatts
	// Keep about 30% headroom for transient spikes and efficient load, rounded up to 50 W.
	recommended := (estimate*13/10 + 49) / 50 * 50
	return &PowerEstimate{EstimatedWatts: estimate, RecommendedWatts: recommended}
}

func powerCheck(selections []Selection) Check {
	check := Check{Rule: RulePowerSupply, Status: StatusInsufficient}
	specs, _ := specsByCategory(selections)
	wattage := specs[Power].Wattage
	if wattage > 0 {
		check.Expected = strconv.Itoa(wattage) + "W"
	}
	estimate := EstimatePower(selections)
	if estimate == nil {
		return check
	}
	check.Actual = strconv.Itoa(estimate.EstimatedWatts) + "W"
	switch {
	case wattage <= 0:
	case wattage < estimate.EstimatedWatts:
		check.Status = StatusMismatch
	case wattage < estimate.RecommendedWatts:
		check.Status = StatusWarning
	default:
		check.Status = StatusMatch
	}
	return check
}

// RuleCategories lists the categories each rule reads.
var RuleCategories = map[string][]Category{
	RuleCPUSocket:        {CPU, Motherboard},
	RuleMemoryGeneration: {Memory, Motherboard},
	RuleCaseFormFactor:   {Case, Motherboard},
	RuleCoolerSocket:     {Cooler, CPU, Motherboard},
	RulePowerSupply:      {Power, CPU, Graphics},
}

func RuleInvolves(rule string, category Category) bool {
	return slices.Contains(RuleCategories[rule], category)
}
