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
	RuleMemorySlots      = "memory_slots"
	RuleM2Slots          = "m2_slots"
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
		memorySlotsCheck(selections, board),
		m2SlotsCheck(selections, board),
	}
}

// memorySlotsCheck compares the sticks the build needs (count times sticks per
// pack) with the board's RAM slots.
func memorySlotsCheck(selections []Selection, board Specs) Check {
	check := Check{Rule: RuleMemorySlots, Status: StatusInsufficient}
	if board.MemorySlots > 0 {
		check.Expected = strconv.Itoa(board.MemorySlots)
	}
	i := slices.IndexFunc(selections, func(s Selection) bool { return s.Category == Memory })
	if i < 0 || selections[i].Specs.Sticks <= 0 {
		return check
	}
	sticks := int(selections[i].Units()) * selections[i].Specs.Sticks
	check.Actual = strconv.Itoa(sticks)
	return slotCheck(check, sticks, board.MemorySlots)
}

// m2SlotsCheck compares the build's NVMe drives with the board's M.2 slots. It
// waits while any drive's type is unknown.
func m2SlotsCheck(selections []Selection, board Specs) Check {
	check := Check{Rule: RuleM2Slots, Status: StatusInsufficient}
	if board.M2Slots > 0 {
		check.Expected = strconv.Itoa(board.M2Slots)
	}
	nvme, drives := 0, 0
	for _, s := range selections {
		if s.Category != Storage {
			continue
		}
		drives++
		switch NormalizeSpecs(s.Specs).DriveType {
		case "":
			return check
		case "NVME":
			nvme++
		}
	}
	if drives == 0 {
		return check
	}
	check.Actual = strconv.Itoa(nvme)
	return slotCheck(check, nvme, board.M2Slots)
}

func slotCheck(check Check, need, slots int) Check {
	if slots <= 0 {
		return check
	}
	check.Status = StatusMatch
	if need > slots {
		check.Status = StatusMismatch
	}
	return check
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
	RuleMemorySlots:      {Memory, Motherboard},
	RuleM2Slots:          {Storage, Motherboard},
}

func RuleInvolves(rule string, category Category) bool {
	return slices.Contains(RuleCategories[rule], category)
}

// RuleReady reports whether a build with the given categories has the parts a
// rule compares. Until then the rule waits for a part, which is not a lack of
// information about the parts chosen. A graphics card is optional to the power
// check, and the cooler check reads the socket from the CPU or the board.
func RuleReady(rule string, present map[Category]bool) bool {
	switch rule {
	case RuleCoolerSocket:
		return present[Cooler] && (present[CPU] || present[Motherboard])
	case RulePowerSupply:
		return present[Power] && present[CPU]
	}
	for _, category := range RuleCategories[rule] {
		if !present[category] {
			return false
		}
	}
	return true
}
