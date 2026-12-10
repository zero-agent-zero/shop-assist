package interview

import (
	"errors"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"shop-assist/internal/builder"
)

// PartNeed describes one wanted part.
type PartNeed struct {
	Want  string  `json:"want"`  // at most 160 runes
	Query string  `json:"query"` // Digikala search text, 1-80 runes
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
}

// Build tiers.
const (
	TierEconomy  = "economy"
	TierBalanced = "balanced"
	TierPremium  = "premium"
)

// Priorities the visitor may name.
const (
	PriorityQuiet     = "quiet"
	PriorityUpgrade   = "upgrade"
	PriorityPowerCuts = "power_cuts"
	PrioritySmall     = "small"
	PriorityRGB       = "rgb"
	PriorityWifi      = "wifi"
)

var priorityOrder = []string{PriorityQuiet, PriorityUpgrade, PriorityPowerCuts, PrioritySmall, PriorityRGB, PriorityWifi}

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

var defaultShares = map[builder.Category]float64{
	builder.CPU:         0.20,
	builder.Graphics:    0.30,
	builder.Motherboard: 0.12,
	builder.Memory:      0.07,
	builder.Storage:     0.07,
	builder.Power:       0.08,
	builder.Case:        0.06,
	builder.Cooler:      0.04,
}

var defaultQueries = map[builder.Category]string{
	builder.CPU:         "پردازنده",
	builder.Graphics:    "کارت گرافیک",
	builder.Motherboard: "مادربرد",
	builder.Memory:      "رم کامپیوتر",
	builder.Storage:     "اس اس دی",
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
		CPUBrand:      normBrand(n.CPUBrand, cpuBrands),
		Priorities:    normPriorities(n.Priorities),
		Note:          truncateRunes(strings.TrimSpace(n.Note), maxNoteRunes),
	}
	if n.NeedsGraphics {
		out.GPUBrand = normBrand(n.GPUBrand, gpuBrands)
	}
	var total float64
	for _, c := range builder.Categories {
		if c == builder.Graphics && !n.NeedsGraphics {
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
		}
		total += part.Share
		out.Parts[c] = part
	}
	for c, part := range out.Parts {
		part.Share /= total
		out.Parts[c] = part
	}
	return out, nil
}
