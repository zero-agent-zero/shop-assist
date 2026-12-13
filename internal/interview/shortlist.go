package interview

import (
	"regexp"
	"slices"

	"shop-assist/internal/builder"
	"shop-assist/internal/specparse"
	"shop-assist/internal/specread"
)

const (
	// maxMainParts is the shortlist of the parts a build's speed depends on.
	// Each entry is another CPU model or graphics chip, so it shows the AI the
	// shops' range and not the same chip on six cards.
	maxMainParts = 14
	// perPlatform is how many of the cheapest boards of each socket and memory
	// type, and memory kits of each type, stay in the shortlist whatever their
	// place in the price spread: without them a CPU on the list may have no
	// board to go with it.
	perPlatform = 2
)

// boardWifi matches what makers put in the name of a board with Wi-Fi.
var boardWifi = regexp.MustCompile(`(?i)wi-?fi|وای ?فای|\b(?:AX|AC)\b`)

// shortlist keeps the candidates the AI chooses a slot's part from. wifi also
// keeps the cheapest boards with Wi-Fi of each platform.
func shortlist(slot builder.Category, list []candidate, target, ceiling int64, wifi bool) []candidate {
	switch slot {
	case builder.CPU, builder.Graphics:
		return spread(cheapestOfModel(slot, list), target, ceiling, maxMainParts)
	case builder.Motherboard, builder.Memory:
		out := spread(list, target, ceiling, maxPerSource)
		byPrice := slices.Clone(list)
		slices.SortStableFunc(byPrice, cheaperFirst)
		kept := map[string]int{}
		for _, c := range byPrice {
			platform := c.specs.Socket + "|" + c.specs.Memory
			if platform == "|" || c.line() > ceiling {
				continue
			}
			if wifi && slot == builder.Motherboard && boardWifi.MatchString(titleText(c.product)) {
				platform += "|wifi"
			}
			if kept[platform] == perPlatform {
				continue
			}
			kept[platform]++
			if _, ok := findCandidate(out, c.id); !ok {
				out = append(out, c)
			}
		}
		slices.SortStableFunc(out, cheaperFirst)
		return out
	}
	return spread(list, target, ceiling, maxPerSource)
}

func cheaperFirst(a, b candidate) int { return int(sign(a.line() - b.line())) }

// cheapestOfModel keeps the cheapest candidate of each CPU model or graphics
// chip. A tray and a boxed CPU are the same chip at often very different
// prices. A part whose model the title does not name stays.
func cheapestOfModel(slot builder.Category, list []candidate) []candidate {
	list = slices.Clone(list)
	slices.SortStableFunc(list, cheaperFirst)
	seen := map[string]bool{}
	return slices.DeleteFunc(list, func(c candidate) bool {
		title := c.product.Title + " " + c.product.TitleEn
		model := specparse.CPUModel(title)
		if slot == builder.Graphics {
			model = specread.GPUChip(title)
		}
		if model == "" {
			return false
		}
		again := seen[model]
		seen[model] = true
		return again
	})
}

// currentSockets are the desktop platforms still sold new.
var currentSockets = []string{"AM4", "AM5", "LGA1200", "LGA1700", "LGA1851"}

// currentPlatforms leaves out CPUs and boards of retired platforms when the
// budget covers a build without them. Shops still list ten-year-old CPUs for a
// few million tomans; they are for a budget nothing newer fits. dropped
// reports whether anything was left out.
func (s *Suggester) currentPlatforms(needs Needs, found map[builder.Category][]candidate) (current map[builder.Category][]candidate, dropped bool) {
	current = make(map[builder.Category][]candidate, len(found))
	for slot, list := range found {
		if slot == builder.CPU || slot == builder.Motherboard {
			list = slices.DeleteFunc(slices.Clone(list), func(c candidate) bool {
				return c.specs.Socket != "" && !slices.Contains(currentSockets, c.specs.Socket)
			})
			if len(list) == 0 {
				return found, false
			}
			dropped = dropped || len(list) < len(found[slot])
		}
		current[slot] = list
	}
	r := &run{s: s, needs: needs, cands: current, found: current, reads: map[readKey]specRead{}}
	least, parts := r.cheapestFitting()
	// Specs not read yet count as fitting, so the real least may be higher.
	if parts == nil || least > needs.BudgetTomans-needs.BudgetTomans/budgetMargin {
		return found, false
	}
	return current, dropped
}

// upgradeOrder is the order balanced spends what the cheapest build leaves.
var upgradeOrder = []builder.Category{builder.Graphics, builder.CPU, builder.Storage, SlotHDD, builder.Power, builder.Memory,
	builder.Motherboard, builder.Cooler, builder.Case}

// balanced is the build Go makes without the AI, for when the AI gives none:
// the cheapest parts that fit, each then raised as far as its price target and
// the budget allow. nil when no combination fits.
func (r *run) balanced() *attempt {
	_, parts := r.cheapestFitting()
	if parts == nil {
		return nil
	}
	a := newAgentAttempt()
	for _, c := range parts {
		a.picks[c.slot] = c
	}
	r.offer(parts)
	a = r.check(a)
	for _, slot := range upgradeOrder {
		current, ok := a.picks[slot]
		if !ok {
			continue
		}
		target := targetTomans(r.needs, slot)
		for _, c := range slices.Backward(r.cands[slot]) { // dearest first
			if c.line() <= current.line() {
				break
			}
			if c.line() > target || r.pickSpec(c).specs == nil {
				continue
			}
			next := newAgentAttempt()
			for k, v := range a.picks {
				next.picks[k] = v
			}
			next.picks[slot] = c
			if next = r.check(next); addsNothing(a, next) && unknowns(next) <= unknowns(a) {
				a = next
				break
			}
		}
	}
	return a
}

// unknowns counts the compatibility rules whose specs are not all known.
func unknowns(a *attempt) int {
	n := 0
	for _, check := range a.review.Checks {
		if check.Status == builder.StatusInsufficient {
			n++
		}
	}
	return n
}

// platformKnown reports whether the CPU, board and memory are known, not only
// presumed, to fit each other.
func platformKnown(a *attempt) bool {
	for _, check := range a.review.Checks {
		if (check.Rule == builder.RuleCPUSocket || check.Rule == builder.RuleMemoryGeneration) && check.Status != builder.StatusMatch {
			return false
		}
	}
	return true
}
