package interview

import (
	"strings"
	"unicode/utf8"

	"shop-assist/internal/builder"
)

// shareNudge multiplies one category's budget share.
type shareNudge struct {
	category builder.Category
	factor   float64
}

// tierNudges and priorityNudges shift budget shares toward what the visitor
// asked for. Several may apply; they compound.
var (
	tierNudges = map[string][]shareNudge{
		TierPremium: {{builder.Power, 1.25}, {builder.Motherboard, 1.15}},
		TierEconomy: {{builder.Case, 0.8}, {builder.Cooler, 0.8}},
	}
	priorityNudges = map[string][]shareNudge{
		PriorityUpgrade:   {{builder.Power, 1.2}, {builder.Motherboard, 1.15}},
		PriorityPowerCuts: {{builder.Power, 1.2}},
		PriorityQuiet:     {{builder.Cooler, 1.3}, {builder.Case, 1.1}},
	}
)

// nudgeShares applies the tier and priority nudges to normalized needs and
// renormalizes the shares to sum to 1. Call it once per suggestion.
func nudgeShares(n Needs) Needs {
	nudges := tierNudges[n.Tier]
	for _, p := range n.Priorities {
		nudges = append(nudges, priorityNudges[p]...)
	}
	if len(nudges) == 0 {
		return n
	}
	parts := make(map[builder.Category]PartNeed, len(n.Parts))
	for c, p := range n.Parts {
		parts[c] = p
	}
	for _, nudge := range nudges {
		if p, ok := parts[nudge.category]; ok {
			p.Share *= nudge.factor
			parts[nudge.category] = p
		}
	}
	var total float64
	for _, p := range parts {
		total += p.Share
	}
	for c, p := range parts {
		p.Share /= total
		parts[c] = p
	}
	n.Parts = parts
	return n
}

// Tip ids, shown by the browser in the visitor's language.
const (
	TipUPS        = "ups"
	TipUpgradePSU = "upgrade_psu"
	TipLeftOver   = "left_over"
)

// tips returns the fixed advice for these needs and the build's total.
func tips(n Needs, total int64) []string {
	out := []string{}
	has := func(p string) bool {
		for _, q := range n.Priorities {
			if q == p {
				return true
			}
		}
		return false
	}
	if has(PriorityPowerCuts) {
		out = append(out, TipUPS)
	}
	if has(PriorityUpgrade) {
		out = append(out, TipUpgradePSU)
	}
	if n.Tier == TierEconomy && total < n.BudgetTomans*9/10 {
		out = append(out, TipLeftOver)
	}
	return out
}

var tierLines = map[string]string{
	TierEconomy: "Tier economy: favour the best price/performance and skip premium extras.\n",
	TierPremium: "Tier premium: prefer trusted brands and a quality power supply and motherboard.\n",
}

var priorityLines = map[string]string{
	PriorityQuiet:     "Priority quiet: prefer larger coolers and quiet cases.\n",
	PriorityUpgrade:   "Priority upgrade: a power supply with headroom for a stronger graphics card later.\n",
	PriorityPowerCuts: "Priority power cuts: a reputable power supply with protections against unstable voltage.\n",
	PrioritySmall:     "Priority small: a compact case and a matching motherboard size.\n",
	PriorityRGB:       "Priority RGB: prefer RGB parts when the price is close.\n",
	PriorityWifi:      "Priority Wi-Fi: a motherboard with Wi-Fi.\n",
}

// preferenceLines tells the pick step about the tier and priorities.
func preferenceLines(n Needs) string {
	out := tierLines[n.Tier]
	for _, p := range n.Priorities {
		out += priorityLines[p]
	}
	return out
}

// brandKeywords are lower-case words in a product title that name the brand,
// per category: an AMD CPU says Ryzen, an AMD graphics card says Radeon.
var brandKeywords = map[builder.Category]map[string][]string{
	builder.CPU: {
		"intel": {"intel", "core i", "core ultra", "اینتل"},
		"amd":   {"amd", "ryzen", "ای ام دی", "رایزن"},
	},
	builder.Graphics: {
		"nvidia": {"nvidia", "geforce", "rtx", "gtx", "انویدیا"},
		"amd":    {"radeon", "rx ", "amd", "رادئون"},
		"intel":  {"arc ", "intel", "اینتل"},
	},
}

// persianBrand is the brand word added to a Digikala search.
var persianBrand = map[string]string{"intel": "اینتل", "amd": "ای ام دی", "nvidia": "انویدیا"}

// brandFor is the brand the visitor chose for a category, or "".
func brandFor(n Needs, c builder.Category) string {
	switch c {
	case builder.CPU:
		return n.CPUBrand
	case builder.Graphics:
		return n.GPUBrand
	}
	return ""
}

// matchesBrand reports whether a title names the brand; no brand matches all.
func matchesBrand(c builder.Category, brand, text string) bool {
	if brand == "" {
		return true
	}
	text = strings.ToLower(text) + " "
	for _, k := range brandKeywords[c][brand] {
		if strings.Contains(text, k) {
			return true
		}
	}
	return false
}

// brandQuery adds the brand's Persian word to a search that does not already
// name the brand, unless that would pass the 80-rune query limit.
func brandQuery(c builder.Category, query, brand string) string {
	if brand == "" || matchesBrand(c, brand, query) {
		return query
	}
	out := query + " " + persianBrand[brand]
	if utf8.RuneCountInString(out) > 80 {
		return query
	}
	return out
}
