package interview

import (
	"context"
	"slices"

	"shop-assist/internal/builder"
)

// maxRepairReads bounds the spec reads of parts the AI did not pick.
const maxRepairReads = 3

// repairOrder is the order failing categories are repaired in.
var repairOrder = []builder.Category{builder.CPU, builder.Motherboard, builder.Memory, builder.Cooler, builder.Case, builder.Power}

// repair fixes failed checks without another AI pick. For every category in
// a mismatch (or the CPU for display_output), in repairOrder, it tries the
// category's other candidates cheapest first and keeps the first that lowers
// the misfits without adding one, even when it costs more. Then, while over budget, it
// takes the most over-target parts first and swaps in the cheapest candidate
// that lowers the total without adding a failure. Reads of parts the AI did
// not pick are capped at maxRepairReads; what cannot be repaired stays as a
// failure in the result.
func (r *run) repair(ctx context.Context, a *attempt) (*attempt, error) {
	for _, c := range repairOrder {
		if _, ok := a.picks[c]; !ok || !failsFor(a, c) {
			continue
		}
		better, err := r.swap(ctx, a, c, func(old, next *attempt) bool {
			return misfits(next) < misfits(old) && addsNoMisfit(old, next)
		})
		if err != nil {
			return nil, err
		}
		a = better
	}
	for _, c := range r.overTarget(a) {
		if !slices.Contains(a.failures, "budget") {
			break
		}
		cheaper, err := r.swapCheaper(ctx, a, c, func(old, next *attempt) bool {
			return next.review.TotalTomans < old.review.TotalTomans && addsNothing(old, next)
		})
		if err != nil {
			return nil, err
		}
		a = cheaper
	}
	return a, nil
}

// failsFor reports whether a failure of a involves category c.
func failsFor(a *attempt, c builder.Category) bool {
	return slices.ContainsFunc(a.failures, func(f string) bool {
		if f == "display_output" {
			return c == builder.CPU
		}
		return f != "budget" && builder.RuleInvolves(f, c)
	})
}

// addsNothing reports whether next has no failure old did not have.
func addsNothing(old, next *attempt) bool {
	for _, f := range next.failures {
		if !slices.Contains(old.failures, f) {
			return false
		}
	}
	return true
}

// addsNoMisfit is addsNothing without the budget: parts that fit come first.
func addsNoMisfit(old, next *attempt) bool {
	for _, f := range next.failures {
		if f != "budget" && !slices.Contains(old.failures, f) {
			return false
		}
	}
	return true
}

// overTarget lists the categories priced over their target, most over first.
func (r *run) overTarget(a *attempt) []builder.Category {
	type over struct {
		c      builder.Category
		tomans int64
	}
	var list []over
	for c, cand := range a.picks {
		if d := cand.line() - targetTomans(r.needs, c); d > 0 {
			list = append(list, over{c, d})
		}
	}
	slices.SortFunc(list, func(x, y over) int {
		if x.tomans != y.tomans {
			return int(sign(y.tomans - x.tomans))
		}
		return slices.Index(slotOrder, x.c) - slices.Index(slotOrder, y.c)
	})
	out := make([]builder.Category, len(list))
	for i, o := range list {
		out[i] = o.c
	}
	return out
}

// swap tries category c's other candidates, cheapest first, and returns the
// first attempt accept takes, or a unchanged. A candidate that reads as not
// of its category is skipped.
func (r *run) swap(ctx context.Context, a *attempt, c builder.Category, accept func(old, next *attempt) bool) (*attempt, error) {
	return r.swapWhere(ctx, a, c, func(candidate) bool { return true }, accept)
}

// swapCheaper is swap over the candidates priced below the current pick, so
// no read is spent on a part that cannot lower the total.
func (r *run) swapCheaper(ctx context.Context, a *attempt, c builder.Category, accept func(old, next *attempt) bool) (*attempt, error) {
	price := a.picks[c].line()
	return r.swapWhere(ctx, a, c, func(cand candidate) bool { return cand.line() < price }, accept)
}

func (r *run) swapWhere(ctx context.Context, a *attempt, c builder.Category, try func(candidate) bool, accept func(old, next *attempt) bool) (*attempt, error) {
	current := a.picks[c]
	for _, cand := range r.cands[c] {
		if cand.id == current.id || !try(cand) {
			continue
		}
		ok, err := r.tryRead(ctx, cand)
		if err != nil {
			return nil, err
		}
		if !ok || !r.usable(cand) {
			continue
		}
		next := &attempt{picks: map[builder.Category]candidate{}, why: a.why, alts: a.alts}
		for k, v := range a.picks {
			next.picks[k] = v
		}
		next.picks[c] = cand
		if accept(a, r.check(next)) {
			if next.why[c] != "" {
				next.why = cloneWhy(a.why)
				delete(next.why, c)
			}
			return next, nil
		}
	}
	return a, nil
}

func cloneWhy(why map[builder.Category]string) map[builder.Category]string {
	out := make(map[builder.Category]string, len(why))
	for k, v := range why {
		out[k] = v
	}
	return out
}
