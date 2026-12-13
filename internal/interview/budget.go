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
// found cost clearly more than the budget.
type BudgetShortError struct {
	MinTomans int64
	Built     bool // known only after the AI pick: the suggestion was used up
}

func (e *BudgetShortError) Error() string {
	return fmt.Sprintf("budget short: at least %d tomans", e.MinTomans)
}

// displayOnly matches graphics cards that only drive a screen (GT 710, HD
// 6450, R5 230, Quadro T400 and their like), which no build that needs a
// graphics card should get.
var displayOnly = regexp.MustCompile(`\bgt ?-?(210|220|610|620|630|640|710|720|730|740|1030)([^0-9]|$)|\bn730|\bhd ?-?[4-8][0-9]{3}\b|\br[57] ?-?2[0-4]0\b|\bnvs\b|\bt[46]00\b`)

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
		if len(list) > 0 {
			total += cheapest(list)
		}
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
		out[slot] = shortlist(slot, list, target, floor+spare, slices.Contains(needs.Priorities, PriorityWifi))
	}
	needs.Parts = parts
	return needs, out
}

// spread keeps at most limit candidates across the prices the budget
// can reach: the cheapest, the dearest affordable, the one nearest the target
// and others evenly between, with one step above when there is room.
func spread(list []candidate, target, ceiling int64, limit int) []candidate {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	if len(list) <= limit {
		return list
	}
	reach := 0
	for reach < len(list) && list[reach].line() <= ceiling {
		reach++
	}
	reach = min(max(reach+1, limit), len(list))
	list = list[:reach]
	if len(list) <= limit {
		return list
	}
	keep := map[int]bool{}
	for i := range limit {
		keep[i*(len(list)-1)/(limit-1)] = true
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
	out := make([]candidate, 0, limit)
	for i, c := range list {
		if keep[i] {
			out = append(out, c)
		}
	}
	return out
}

func abs(v int64) int64 { return v * sign(v) }

// fitOrder is the order cheapestFitting chooses slots in: parts that limit
// each other come together, so a misfit is seen early.
var fitOrder = []builder.Category{builder.Motherboard, builder.CPU, builder.Memory, builder.Cooler, builder.Case,
	builder.Storage, SlotHDD, builder.Graphics, builder.Power}

// maxFitSteps bounds the part choices tried.
const maxFitSteps = 300_000

// minimumCompatible is the least a build can cost with its parts fitting each
// other as far as their known specs tell (an unknown spec counts as fitting),
// and with a CPU with built-in graphics when there is no graphics card. The
// cheapest of each slot alone, as minimumTomans adds them, can be a DDR4 kit
// beside only DDR5 boards, a build that cannot be made. With no fitting
// combination at all it is minimumTomans; settle then refuses the build.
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
	r.offer(parts)
}

// fitPool is every part the searches found, not only the shortlist around
// each price target: a fitting board can cost more than the target and still
// make the cheapest build. A slot the shortlist dropped stays dropped, and so
// does a part read as not of its category.
func (r *run) fitPool() map[builder.Category][]candidate {
	pool := map[builder.Category][]candidate{}
	for slot, list := range r.cands {
		all := slices.Clone(list)
		for _, c := range r.found[slot] {
			if _, ok := findCandidate(list, c.id); !ok {
				all = append(all, c)
			}
		}
		pool[slot] = slices.DeleteFunc(all, func(c candidate) bool {
			read, ok := r.known(c)
			return ok && read.known && !read.result.MatchesCategory
		})
		slices.SortStableFunc(pool[slot], func(a, b candidate) int { return int(sign(a.line() - b.line())) })
	}
	return pool
}

// cheapestFitting is minimumCompatible with the parts it chose, one per slot
// (none when no combination fits).
func (r *run) cheapestFitting() (int64, []candidate) {
	pool := r.fitPool()
	var slots []builder.Category
	for _, slot := range fitOrder {
		if list, ok := pool[slot]; ok {
			if len(list) == 0 {
				return minimumTomans(pool), nil
			}
			slots = append(slots, slot)
		}
	}
	needsIGPU := len(pool[builder.Graphics]) == 0 && !r.needs.NeedsGraphics
	sels := make([][]builder.Selection, len(slots))
	rest := make([]int64, len(slots)+1) // the least the slots from i on cost
	for i := len(slots) - 1; i >= 0; i-- {
		rest[i] = rest[i+1] + cheapest(pool[slots[i]])
		for _, c := range pool[slots[i]] {
			sel := builder.Selection{Category: c.category, Quantity: c.count()}
			if specs := r.pickSpec(c).specs; specs != nil {
				sel.Specs = *specs
			}
			sels[i] = append(sels[i], sel)
		}
	}
	best, steps := int64(-1), 0
	picked := make([]candidate, len(slots))
	chosen := make([]builder.Selection, len(slots))
	var bestParts []candidate
	var walk func(i int, sum int64)
	walk = func(i int, sum int64) {
		if i == len(slots) {
			best, bestParts = sum, slices.Clone(picked)
			return
		}
		for j, c := range pool[slots[i]] {
			if steps >= maxFitSteps || best >= 0 && sum+c.line()+rest[i+1] >= best {
				return // sorted: the rest are dearer
			}
			steps++
			picked[i], chosen[i] = c, sels[i][j]
			if fits(chosen[:i+1], needsIGPU) {
				walk(i+1, sum+c.line())
			}
		}
	}
	walk(0, 0)
	if best < 0 {
		return minimumTomans(pool), nil
	}
	return best, bestParts
}

// fits reports whether the parts pass every compatibility rule their known
// specs can decide, and, when needsIGPU, the CPU is not known to lack
// built-in graphics.
func fits(sels []builder.Selection, needsIGPU bool) bool {
	for _, sel := range sels {
		if ig := sel.Specs.IntegratedGraphics; needsIGPU && sel.Category == builder.CPU && ig != nil && !*ig {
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
