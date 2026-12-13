package interview

import (
	"slices"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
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
		PriorityUpgrade: {{builder.Power, 1.2}, {builder.Motherboard, 1.15}},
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
	PriorityUpgrade: "Priority upgrade: a power supply with headroom for a stronger graphics card later.\n",
	PrioritySmall:   "Priority small: a compact case and a matching motherboard size.\n",
	PriorityRGB:     "Priority RGB: prefer RGB parts when the price is close.\n",
	PriorityWifi:    "Priority Wi-Fi: a motherboard with Wi-Fi (its title says WIFI, AX or AC). Take one whenever one fits, and save on another part before giving it up.\n",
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

// persianBrand is the brand word added to a shop search.
var persianBrand = map[string]string{"intel": "اینتل", "amd": "ای ام دی", "nvidia": "انویدیا"}

// brandFor is the brand the visitor chose for a slot, or "".
func brandFor(n Needs, slot builder.Category) string {
	switch slot {
	case builder.CPU:
		return n.CPUBrand
	case builder.Graphics:
		return n.GPUBrand
	case builder.Motherboard:
		return n.BoardBrand
	case builder.Memory:
		return n.MemoryBrand
	case builder.Storage:
		return n.SSDBrand
	case SlotHDD:
		return n.HDDBrand
	case builder.Power:
		return n.PowerBrand
	case builder.Case:
		return n.CaseBrand
	case builder.Cooler:
		return n.CoolerBrand
	}
	return ""
}

// slotGroup is the brand group of a slot whose brands come from brandTable.
func slotGroup(slot builder.Category) string {
	for g, s := range groupSlot {
		if s == slot {
			return g
		}
	}
	return ""
}

// matchesBrand reports whether a title names the brand; no brand matches all.
func matchesBrand(slot builder.Category, brandID, text string) bool {
	if brandID == "" {
		return true
	}
	if g := slotGroup(slot); g != "" && slot != builder.Graphics {
		b, ok := groupBrand(g, brandID)
		return ok && namesBrand(b, titleText(shop.Listing{Title: text}))
	}
	text = strings.ToLower(text) + " "
	for _, k := range brandKeywords[slot][brandID] {
		if strings.Contains(text, k) {
			return true
		}
	}
	return false
}

// brandWord is the word added to a shop search for a brand: Persian for
// CPU and graphics brands, else the brand's first Persian word.
func brandWord(slot builder.Category, brandID string) string {
	if w, ok := persianBrand[brandID]; ok && (slot == builder.CPU || slot == builder.Graphics) {
		return w
	}
	b, ok := groupBrand(slotGroup(slot), brandID)
	if !ok {
		return ""
	}
	return searchWord(b)
}

// searchWord is the brand's Persian spelling, else its first word.
func searchWord(b brand) string {
	if w := persianName(b); w != "" {
		return w
	}
	return strings.TrimSpace(b.words[0])
}

// slotMaker is the maker chosen apart from the slot's brand: a graphics
// card's, whose brand is its chip.
func slotMaker(n Needs, slot builder.Category) (brand, bool) {
	if slot != builder.Graphics || n.GPUMaker == "" {
		return brand{}, false
	}
	return groupBrand(groupGraphics, n.GPUMaker)
}

// excludedFor are the ids of the brands the visitor excluded for a slot.
func excludedFor(n Needs, slot builder.Category) []string {
	return n.ExcludedBrands[slotGroup(slot)]
}

// namesExcluded reports whether a title names a brand excluded for the slot.
func namesExcluded(n Needs, slot builder.Category, text string) bool {
	padded := titleText(shop.Listing{Title: text})
	return slices.ContainsFunc(excludedFor(n, slot), func(id string) bool {
		b, ok := groupBrand(slotGroup(slot), id)
		return ok && namesBrand(b, padded)
	})
}

// allowedQueries are further searches for a slot with excluded brands, naming
// brands still allowed: the excluded ones may fill the plain search's results.
func allowedQueries(n Needs, slot builder.Category, query string) []string {
	excluded := excludedFor(n, slot)
	if len(excluded) == 0 {
		return nil
	}
	var out []string
	for _, b := range brandTable[slotGroup(slot)] {
		if len(out) == 3 {
			break
		}
		if with := query + " " + searchWord(b); !slices.Contains(excluded, b.id) && utf8.RuneCountInString(with) <= 80 {
			out = append(out, with)
		}
	}
	return out
}

// matchesSlot reports whether a title fits every brand chosen or excluded for
// the slot.
func matchesSlot(n Needs, slot builder.Category, text string) bool {
	if namesExcluded(n, slot, text) {
		return false
	}
	if m, ok := slotMaker(n, slot); ok && !namesBrand(m, titleText(shop.Listing{Title: text})) {
		return false
	}
	return matchesBrand(slot, brandFor(n, slot), text)
}

// slotQuery adds the chosen brands to a slot's search.
func slotQuery(n Needs, slot builder.Category, query string) string {
	out := brandQuery(slot, query, brandFor(n, slot))
	if m, ok := slotMaker(n, slot); ok && !namesBrand(m, titleText(shop.Listing{Title: out})) {
		if with := out + " " + searchWord(m); utf8.RuneCountInString(with) <= 80 {
			return with
		}
	}
	return out
}

func isLatin(s string) bool {
	for _, r := range s {
		if r > 0x7f {
			return false
		}
	}
	return true
}

// brandQuery adds the brand's word to a search that does not already name
// the brand, unless that would pass the 80-rune query limit.
func brandQuery(slot builder.Category, query, brandID string) string {
	if brandID == "" || matchesBrand(slot, brandID, query) {
		return query
	}
	out := query + " " + brandWord(slot, brandID)
	if utf8.RuneCountInString(out) > 80 {
		return query
	}
	return out
}
