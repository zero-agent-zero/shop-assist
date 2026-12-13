package interview

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"shop-assist/internal/builder"
)

// ErrNoCompatible means no combination of the parts found fits together.
var ErrNoCompatible = errors.New("no compatible build")

const (
	// settleTries bounds how often a cheapest build whose full reads show it
	// does not fit is replaced by the next one.
	settleTries = 8
	// previewRounds and previewCheapestTimeout bound looking up the specs of
	// the cheapest build's parts; each round is one build.
	previewRounds          = 8
	previewCheapestTimeout = 6 * time.Second
	settleTimeout          = 20 * time.Second
)

// misfits counts the failures that are about the parts, not the price.
func misfits(a *attempt) int {
	n := 0
	for _, f := range a.failures {
		if f != "budget" {
			n++
		}
	}
	return n
}

// incompatible reports whether the parts are known not to work together: a
// failed compatibility rule, or no graphics card beside a CPU known to have
// no built-in graphics. A CPU whose graphics are unknown is only a failure
// the visitor is shown.
func incompatible(a *attempt) bool {
	for _, f := range a.failures {
		switch f {
		case "budget":
		case "display_output":
			i := slices.IndexFunc(a.selections, func(s builder.Selection) bool { return s.Category == builder.CPU })
			if i >= 0 && a.selections[i].Specs.IntegratedGraphics != nil {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func overMargin(total, budget int64) bool { return total > budget+budget/budgetMargin }

// settle has the last word on a build: parts that do not fit together are
// never returned, whatever the budget. Its parts are first compared across
// the shops, so each is bought where it costs least. When the build misfits or is over
// budget, the cheapest build that fits takes its place if it is better. One
// that costs clearly more than the budget is asked about first, unless the
// visitor already said to build anyway.
func (r *run) settle(ctx context.Context, a *attempt) (*attempt, error) {
	a = r.crossCheckPicks(ctx, a)
	if misfits(a) > 0 || slices.Contains(a.failures, "budget") {
		ctx, cancel := context.WithTimeout(ctx, settleTimeout)
		defer cancel()
		if next := r.cheapestCompatible(ctx, a); next != nil {
			next = r.crossCheckPicks(ctx, next)
			if misfits(next) < misfits(a) || misfits(next) == misfits(a) && next.review.TotalTomans < a.review.TotalTomans {
				a = next
			}
		}
	}
	if incompatible(a) {
		log.Printf("interview: no compatible build (%v)", a.failures)
		return nil, ErrNoCompatible
	}
	if total := a.review.TotalTomans; overMargin(total, r.needs.BudgetTomans) && !r.needs.AcceptOver {
		return nil, &BudgetShortError{MinTomans: total, Built: true}
	}
	return a, nil
}

// cheapestCompatible is the cheapest build whose parts fit once their specs
// are read, or nil. It keeps the reasons given for parts it shares with a.
func (r *run) cheapestCompatible(ctx context.Context, a *attempt) *attempt {
	var best *attempt
	for range settleTries {
		r.previewCheapest(ctx)
		_, parts := r.cheapestFitting()
		if parts == nil {
			break
		}
		next := newAgentAttempt()
		for _, c := range parts {
			next.picks[c.slot] = c
			if a.picks[c.slot].id == c.id {
				next.alts[c.slot] = a.alts[c.slot]
				if why := a.why[c.slot]; why != "" {
					next.why[c.slot] = why
				}
			}
		}
		if best != nil && samePicks(best, next) {
			break // reading its parts changed nothing
		}
		r.offer(parts)
		var wg sync.WaitGroup
		for _, c := range parts {
			// A part that cannot be read keeps its unknown specs.
			wg.Go(func() { _, _ = r.readWeb(ctx, c) })
		}
		wg.Wait()
		if !r.agentCategoriesMatch(next) {
			continue
		}
		next = r.check(next)
		if best == nil || misfits(next) < misfits(best) {
			best = next
		}
		if misfits(next) == 0 {
			break
		}
	}
	return best
}

func samePicks(a, b *attempt) bool {
	return maps.EqualFunc(a.picks, b.picks, func(x, y candidate) bool { return x.id == y.id })
}

// previewCheapest looks up, without AI, the specs of the cheapest build's
// parts and goes on to the next cheapest while they turn out not to fit: an
// unknown spec counts as fitting, so a part never looked at would make the
// least a build costs look lower than it is.
func (r *run) previewCheapest(ctx context.Context) {
	if r.s == nil || r.s.o.Parts == nil && r.s.o.Agent == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, previewCheapestTimeout)
	defer cancel()
	tried := map[readKey]bool{}
	for range previewRounds {
		_, parts := r.cheapestFitting()
		var wg sync.WaitGroup
		looked := false
		for _, c := range parts {
			key := readKey{c.product.Ref, c.category}
			if _, known := r.known(c); known || tried[key] {
				continue
			}
			tried[key], looked = true, true
			wg.Go(func() { r.previewCandidate(ctx, c) })
		}
		wg.Wait()
		if !looked || ctx.Err() != nil {
			return
		}
	}
}

// offer adds parts to the shortlists that lack them.
func (r *run) offer(parts []candidate) {
	for _, c := range parts {
		if _, ok := findCandidate(r.cands[c.slot], c.id); !ok {
			r.cands[c.slot] = append(r.cands[c.slot], c)
		}
	}
}
