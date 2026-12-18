package interview

import (
	"errors"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"shop-assist/internal/builder"
)

// PartNeed describes one wanted part.
type PartNeed struct {
	Want  string  `json:"want"`  // at most 160 runes
	Query string  `json:"query"` // shop search text, 1-80 runes
	Share float64 `json:"share"` // of the budget; normalized so all shares sum to 1
}

// Needs is the shopping list the chat produces.
type Needs struct {
	BudgetTomans  int64                         `json:"budgetTomans"`
	Summary       string                        `json:"summary"` // at most 200 runes
	NeedsGraphics bool                          `json:"needsGraphics"`
	Parts         map[builder.Category]PartNeed `json:"parts"`
	Tier          string                        `json:"tier"`           // TierEconomy, TierBalanced or TierPremium
	CPUBrand      string                        `json:"cpuBrand"`       // "intel", "amd" or ""
	GPUBrand      string                        `json:"gpuBrand"`       // "nvidia", "amd", "intel" or ""
	Priorities    []string                      `json:"priorities"`     // a subset of priorityOrder
	Note          string                        `json:"note,omitempty"` // the visitor's own words, at most 300 runes
	// Brands for the parts whose makers the visitor picked from live
	// shop results; "" is any brand. Ids are those of brandTable.
	BoardBrand  string `json:"boardBrand,omitempty"`
	MemoryBrand string `json:"memoryBrand,omitempty"`
	SSDBrand    string `json:"ssdBrand,omitempty"`
	HDDBrand    string `json:"hddBrand,omitempty"`
	// GPUMaker is the graphics card's maker; GPUBrand is its chip.
	GPUMaker    string `json:"gpuMaker,omitempty"`
	PowerBrand  string `json:"powerBrand,omitempty"`
	CaseBrand   string `json:"caseBrand,omitempty"`
	CoolerBrand string `json:"coolerBrand,omitempty"`
	// ExcludedBrands are makers the visitor does not want, by brand group
	// ("all brands except these"). A group with a wanted brand has none.
	ExcludedBrands map[string][]string `json:"excludedBrands,omitempty"`
	// AcceptOver builds even when the cheapest parts cost more than the budget.
	AcceptOver bool `json:"acceptOver,omitempty"`
	// Storage is StorageSSD (one SSD) or StorageSplit (a small SSD for the
	// system in slot Storage and a larger HDD in slot SlotHDD).
	Storage string `json:"storage,omitempty"`
	// Capacities and the memory layout the visitor chose. Zero leaves the
	// part unconstrained.
	SSDGB        int `json:"ssdGB,omitempty"`
	HDDGB        int `json:"hddGB,omitempty"`
	MemoryGB     int `json:"memoryGB,omitempty"`
	MemorySticks int `json:"memorySticks,omitempty"`
}

// Storage layouts.
const (
	StorageSSD   = "ssd"
	StorageSplit = "ssd_hdd"
)

// SlotHDD is the second drive's slot: the builder's name for the second
// storage selection. A build's slots are its categories plus this one.
const SlotHDD = builder.Category("storage#1")

// categoryOf is the part category a slot holds.
func categoryOf(slot builder.Category) builder.Category {
	if slot == SlotHDD {
		return builder.Storage
	}
	return slot
}

// slotOrder is builder.Categories with the second drive after the first.
var slotOrder = func() []builder.Category {
	var out []builder.Category
	for _, c := range builder.Categories {
		out = append(out, c)
		if c == builder.Storage {
			out = append(out, SlotHDD)
		}
	}
	return out
}()

// Memory sizes and layouts the steps offer: total GB and sticks.
var memorySizes = []int{8, 16, 32, 64}

// validMemory reports whether total GB in sticks of equal size is offered:
// 1, 2 or 4 sticks of at least 4 GB, at most builder.MaxMemoryCount packs.
func validMemory(gb, sticks int) bool {
	if !slices.Contains(memorySizes, gb) {
		return false
	}
	switch sticks {
	case 1, 2, 4:
		return gb%sticks == 0 && gb/sticks >= 4
	}
	return false
}

// recommendedSticks is the layout suggested for a memory size: two sticks
// (dual channel) unless that makes them smaller than 8 GB.
func recommendedSticks(gb int) int {
	if gb < 16 {
		return 1
	}
	return 2
}

// Drive capacities, in GB (1 TB = 1000).
const (
	minDriveGB = 100
	maxDriveGB = 30_000
)

// Build tiers.
const (
	TierEconomy  = "economy"
	TierBalanced = "balanced"
	TierPremium  = "premium"
)

// Priorities the visitor may name.
const (
	PriorityUpgrade = "upgrade"
	PrioritySmall   = "small"
	PriorityRGB     = "rgb"
	PriorityWifi    = "wifi"
)

var priorityOrder = []string{PriorityUpgrade, PrioritySmall, PriorityRGB, PriorityWifi}

// brandAliases maps a written brand, lower-cased, to its id.
var brandAliases = map[string]string{
	"intel": "intel", "اینتل": "intel",
	"amd": "amd", "ای ام دی": "amd", "ای‌ام‌دی": "amd", "ایامدی": "amd",
	"nvidia": "nvidia", "انویدیا": "nvidia", "ان ویدیا": "nvidia",
}

var (
	cpuBrands = map[string]bool{"intel": true, "amd": true}
	gpuBrands = map[string]bool{"nvidia": true, "amd": true, "intel": true}
)

// normBrand returns the brand id for s when it is one of allowed, else "".
func normBrand(s string, allowed map[string]bool) string {
	id := brandAliases[strings.ToLower(strings.Join(strings.Fields(s), " "))]
	if !allowed[id] {
		return ""
	}
	return id
}

// normExcluded keeps each group's known brand ids once, sorted, for the
// groups the build has and for which no single brand is wanted.
func normExcluded(in map[string][]string, n Needs) map[string][]string {
	wanted := map[string]string{
		groupBoard: n.BoardBrand, groupMemory: n.MemoryBrand, groupSSD: n.SSDBrand, groupHDD: n.HDDBrand,
		groupGraphics: n.GPUMaker, groupPower: n.PowerBrand, groupCase: n.CaseBrand, groupCooler: n.CoolerBrand,
	}
	var out map[string][]string
	for group, ids := range in {
		if w, ok := wanted[group]; !ok || w != "" ||
			group == groupHDD && n.Storage != StorageSplit || group == groupGraphics && !n.NeedsGraphics {
			continue
		}
		var known []string
		for _, id := range ids {
			if normGroupBrand(group, id) != "" {
				known = append(known, id)
			}
		}
		if len(known) == 0 {
			continue
		}
		slices.Sort(known)
		if out == nil {
			out = map[string][]string{}
		}
		out[group] = slices.Compact(known)
	}
	return out
}

func normTier(s string) string {
	switch t := strings.ToLower(strings.TrimSpace(s)); t {
	case TierEconomy, TierPremium:
		return t
	}
	return TierBalanced
}

// normPriorities keeps the known priorities once each, in priorityOrder.
func normPriorities(in []string) []string {
	seen := map[string]bool{}
	for _, p := range in {
		seen[strings.ToLower(strings.TrimSpace(p))] = true
	}
	out := []string{}
	for _, p := range priorityOrder {
		if seen[p] {
			out = append(out, p)
		}
	}
	return out
}

// ErrBudgetNeeded means the shopping list has no budget yet.
var ErrBudgetNeeded = errors.New("budget needed")

const minBudgetTomans = 1_000_000

// defaultShares fill a share the needs lack: the "mixed" profile's.
var defaultShares = profiles["mixed"].shares

var defaultQueries = map[builder.Category]string{
	builder.CPU:         "پردازنده",
	builder.Graphics:    "کارت گرافیک",
	builder.Motherboard: "مادربرد",
	builder.Memory:      "رم کامپیوتر",
	builder.Storage:     "اس اس دی",
	SlotHDD:             "هارد دیسک اینترنال",
	builder.Power:       "پاور کامپیوتر",
	builder.Case:        "کیس کامپیوتر",
	builder.Cooler:      "خنک کننده پردازنده",
}

func truncateRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// Normalize validates the budget and fills in and cleans the parts.
func (n Needs) Normalize() (Needs, error) {
	// A missing or out-of-range budget both mean the budget must be asked again.
	if n.BudgetTomans < minBudgetTomans || n.BudgetTomans > builder.MaxPriceTomans {
		return Needs{}, ErrBudgetNeeded
	}
	out := Needs{
		BudgetTomans:  n.BudgetTomans,
		Summary:       truncateRunes(strings.TrimSpace(n.Summary), 200),
		NeedsGraphics: n.NeedsGraphics,
		Parts:         map[builder.Category]PartNeed{},
		Tier:          normTier(n.Tier),
		AcceptOver:    n.AcceptOver,
		CPUBrand:      normBrand(n.CPUBrand, cpuBrands),
		Priorities:    normPriorities(n.Priorities),
		Note:          truncateRunes(strings.TrimSpace(n.Note), maxNoteRunes),
		BoardBrand:    normGroupBrand(groupBoard, n.BoardBrand),
		MemoryBrand:   normGroupBrand(groupMemory, n.MemoryBrand),
		SSDBrand:      normGroupBrand(groupSSD, n.SSDBrand),
		PowerBrand:    normGroupBrand(groupPower, n.PowerBrand),
		CaseBrand:     normGroupBrand(groupCase, n.CaseBrand),
		CoolerBrand:   normGroupBrand(groupCooler, n.CoolerBrand),
		Storage:       StorageSSD,
	}
	if n.NeedsGraphics {
		out.GPUBrand = normBrand(n.GPUBrand, gpuBrands)
		out.GPUMaker = normGroupBrand(groupGraphics, n.GPUMaker)
	}
	if validMemory(n.MemoryGB, n.MemorySticks) {
		out.MemoryGB, out.MemorySticks = n.MemoryGB, n.MemorySticks
	}
	if n.SSDGB >= minDriveGB && n.SSDGB <= maxDriveGB {
		out.SSDGB = n.SSDGB
	}
	if strings.TrimSpace(n.Storage) == StorageSplit {
		out.Storage = StorageSplit
		out.HDDBrand = normGroupBrand(groupHDD, n.HDDBrand)
		if n.HDDGB >= minDriveGB && n.HDDGB <= maxDriveGB {
			out.HDDGB = n.HDDGB
		}
	}
	out.ExcludedBrands = normExcluded(n.ExcludedBrands, out)
	var total float64
	for _, c := range slotOrder {
		if c == builder.Graphics && !n.NeedsGraphics || c == SlotHDD && out.Storage != StorageSplit {
			continue
		}
		part := n.Parts[c]
		part.Want = truncateRunes(strings.TrimSpace(part.Want), 160)
		part.Query = strings.Join(strings.FieldsFunc(part.Query, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
		if r := utf8.RuneCountInString(part.Query); r < 1 || r > 80 {
			part.Query = defaultQueries[c]
		}
		if math.IsNaN(part.Share) || part.Share < 1e-6 || part.Share > 1 {
			part.Share = defaultShares[c]
			if out.Storage == StorageSplit && categoryOf(c) == builder.Storage {
				part.Share = defaultShares[builder.Storage] / 2
			}
		}
		total += part.Share
		out.Parts[c] = part
	}
	// Shares that already sum to 1 stay as they are, so normalizing twice
	// gives the same needs (dividing by a total off by rounding would not).
	if math.Abs(total-1) > 1e-9 {
		for c, part := range out.Parts {
			part.Share /= total
			out.Parts[c] = part
		}
	}
	return out, nil
}
