package interview

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"shop-assist/internal/builder"
)

// budgetMargin (a twentieth) is how far over budget the cheapest parts may be
// before the visitor is asked: they come from the first search results, and a
// later search often finds something a little cheaper.
const budgetMargin = 20

// BudgetShortError means the cheapest parts that fit the visitor's choices
// found cost clearly more than the budget; nothing was asked of the AI pick.
type BudgetShortError struct{ MinTomans int64 }

func (e *BudgetShortError) Error() string {
	return fmt.Sprintf("budget short: at least %d tomans", e.MinTomans)
}

// displayOnly matches graphics cards that only drive a screen (GT 710, 730
// and their like), which no build that needs a graphics card should get.
var displayOnly = regexp.MustCompile(`\bgt ?-?(210|220|610|620|630|640|710|720|730|740|1030)([^0-9]|$)`)

// withoutDisplayOnly drops those cards, unless nothing else is left.
func withoutDisplayOnly(list []candidate) []candidate {
	kept := slices.DeleteFunc(slices.Clone(list), func(c candidate) bool {
		return displayOnly.MatchString(titleText(c.product))
	})
	if len(kept) == 0 {
		return list
	}
	return kept
}

func cheapest(list []candidate) int64 {
	return slices.MinFunc(list, func(a, b candidate) int { return int(sign(a.line() - b.line())) }).line()
}

// minimumTomans is the least a build of these candidates can cost: the
// cheapest of each slot, whether or not those fit together.
func minimumTomans(lists map[builder.Category][]candidate) int64 {
	var total int64
	for _, list := range lists {
		total += cheapest(list)
	}
	return total
}

// priceTargets sets each slot's target from live prices and returns the
// candidates offered for it. A slot's cheapest price is reserved first and
// what is left of the budget is split by the slots' shares, so a part that
// is dear today (memory, say) does not push the others' targets out of reach.
// The shares become the targets' part of the budget, which later steps read.
func priceTargets(needs Needs, lists map[builder.Category][]candidate) (Needs, map[builder.Category][]candidate) {
	spare := max(needs.BudgetTomans-minimumTomans(lists), 0)
	var shares float64
	for slot := range lists {
		shares += needs.Parts[slot].Share
	}
	parts := maps.Clone(needs.Parts)
	out := make(map[builder.Category][]candidate, len(lists))
	for slot, list := range lists {
		floor, part := cheapest(list), parts[slot]
		target := floor
		if shares > 0 {
			target += int64(float64(spare) * part.Share / shares)
		}
		part.Share = float64(target) / float64(needs.BudgetTomans)
		parts[slot] = part
		// floor+spare is the dearest the slot can be with every other at its cheapest.
		out[slot] = spread(list, target, floor+spare)
	}
	needs.Parts = parts
	return needs, out
}

// spread keeps at most maxPerSource candidates across the prices the budget
// can reach: the cheapest, the dearest affordable, the one nearest the target
// and others evenly between, with one step above when there is room.
func spread(list []candidate, target, ceiling int64) []candidate {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	if len(list) <= maxPerSource {
		return list
	}
	reach := 0
	for reach < len(list) && list[reach].line() <= ceiling {
		reach++
	}
	reach = min(max(reach+1, maxPerSource), len(list))
	list = list[:reach]
	if len(list) <= maxPerSource {
		return list
	}
	keep := map[int]bool{}
	for i := range maxPerSource {
		keep[i*(len(list)-1)/(maxPerSource-1)] = true
	}
	nearest := 0
	for i, c := range list {
		if abs(c.line()-target) < abs(list[nearest].line()-target) {
			nearest = i
		}
	}
	if !keep[nearest] {
		// It takes the place of the closest even step that is not an end.
		swap := -1
		for i := range keep {
			if i != 0 && i != len(list)-1 && (swap < 0 || abs(int64(i-nearest)) < abs(int64(swap-nearest))) {
				swap = i
			}
		}
		delete(keep, swap)
		keep[nearest] = true
	}
	out := make([]candidate, 0, maxPerSource)
	for i, c := range list {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out
}

func abs(v int64) int64 { return v * sign(v) }

// pairedSlots hold the parts that must fit each other (socket, memory type,
// form factor, cooler mount); the least a build costs is sought over them
// together, the other slots at their cheapest.
var pairedSlots = []builder.Category{builder.CPU, builder.Motherboard, builder.Memory, builder.Cooler, builder.Case}

// maxPairedTries bounds the combinations tried; lists are a handful each.
const maxPairedTries = 300_000

// minimumCompatible is the least a build of the shortlist can cost with its
// CPU, motherboard, memory, cooler and case fitting each other as far as
// their known specs tell (an unknown spec counts as fitting), and with a CPU
// with built-in graphics when there is no graphics card. The cheapest of
// each slot alone, as minimumTomans adds them, can be a DDR4 kit beside only
// DDR5 boards, a build that cannot be made. With no fitting combination at
// all it is minimumTomans: the build then fails its checks and says why.
func (r *run) minimumCompatible() int64 {
	least, _ := r.cheapestFitting()
	return least
}

// widenShortlist adds the parts of the cheapest fitting build to the
// shortlists the AI picks from, when the shortlists lack them: otherwise a
// board dearer than its slot's target (the only DDR4 one, say) is never
// offered and the AI can only build dearer or not at all.
func (r *run) widenShortlist() {
	_, parts := r.cheapestFitting()
	for _, c := range parts {
		list := r.cands[c.slot]
		if !slices.ContainsFunc(list, func(x candidate) bool { return x.id == c.id }) {
			r.cands[c.slot] = append(list, c)
		}
	}
}

// cheapestFitting is minimumCompatible with the paired parts it chose (none
// when no combination fits).
func (r *run) cheapestFitting() (int64, []candidate) {
	// Every part the searches found, not only the shortlist around each
	// price target: a fitting board can cost more than the target and still
	// make the cheapest build. A slot the shortlist dropped stays dropped.
	pool := map[builder.Category][]candidate{}
	for slot, list := range r.cands {
		pool[slot] = list
		if more := r.found[slot]; len(more) > 0 {
			pool[slot] = more
		}
	}
	var rest int64
	var slots []builder.Category
	for slot, list := range pool {
		if len(list) == 0 {
			continue
		}
		if slices.Contains(pairedSlots, slot) {
			slots = append(slots, slot)
		} else {
			rest += cheapest(list)
		}
	}
	slices.Sort(slots)
	lists := make([][]candidate, len(slots))
	for i, slot := range slots {
		lists[i] = slices.SortedFunc(slices.Values(pool[slot]), func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	}
	needsIGPU := len(pool[builder.Graphics]) == 0 && !r.needs.NeedsGraphics
	best, tries := int64(-1), 0
	picked := make([]candidate, len(slots))
	var bestParts []candidate
	var walk func(i int, sum int64)
	walk = func(i int, sum int64) {
		if tries >= maxPairedTries {
			return
		}
		if i == len(slots) {
			tries++
			if r.fits(picked, needsIGPU) {
				best = sum
				bestParts = slices.Clone(picked)
			}
			return
		}
		for _, c := range lists[i] {
			if best >= 0 && sum+c.line() >= best {
				break // sorted: the rest are dearer
			}
			picked[i] = c
			walk(i+1, sum+c.line())
		}
	}
	walk(0, 0)
	if best < 0 {
		return minimumTomans(pool), nil
	}
	return rest + best, bestParts
}

// fits reports whether the parts pass every compatibility rule their known
// specs can decide, and, when needsIGPU, the CPU is not known to lack
// built-in graphics.
func (r *run) fits(parts []candidate, needsIGPU bool) bool {
	sels := make([]builder.Selection, len(parts))
	for i, c := range parts {
		sels[i] = builder.Selection{Category: c.category, Quantity: c.count()}
		if specs := r.pickSpec(c).specs; specs != nil {
			sels[i].Specs = *specs
		}
		if needsIGPU && c.category == builder.CPU && sels[i].Specs.IntegratedGraphics != nil && !*sels[i].Specs.IntegratedGraphics {
			return false
		}
	}
	for _, check := range builder.CheckCompatibility(sels) {
		if check.Status == builder.StatusMismatch {
			return false
		}
	}
	return true
}
