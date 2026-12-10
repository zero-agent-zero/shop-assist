package interview

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
	"shop-assist/internal/specverify"
)

// SpecReader reads a Digikala product's specs (specread.Reader).
type SpecReader interface {
	Read(ctx context.Context, productID int64, category builder.Category,
		load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (specread.Result, error)
}

// Learner queues a Digikala part for background verification.
type Learner interface{ Learn(c specverify.Candidate) }

// Options configures a Suggester.
type PartObserver interface {
	ObserveProducts(context.Context, builder.Category, string, []pricing.Product) error
}

type Options struct {
	Parts PartObserver
	Agent interface {
		Converse(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error)
	}
	Chat    specread.Chatter
	Prices  pricing.PriceSource
	Tables  pricing.SpecSource
	Reader  SpecReader
	Signer  pricing.Signer
	Learner Learner // may be nil
	Now     func() time.Time
}

// Alternative is a part that may replace a pick without a new mismatch.
type Alternative struct {
	Selection   builder.Selection `json:"selection"`
	DeltaTomans int64             `json:"deltaTomans"`
}

// Result is a suggested build. Every number in it comes from Go.
type Result struct {
	Selections []builder.Selection `json:"selections"` // signed quotes, DigikalaToken set
	// Slots names each selection's build slot, in order: its category, or
	// "storage#1" for a second drive. Why and Alternatives are keyed by slot.
	Slots        []builder.Category                 `json:"slots"`
	Why          map[builder.Category]string        `json:"why"`
	Alternatives map[builder.Category][]Alternative `json:"alternatives"`
	Review       builder.Review                     `json:"review"`
	TotalTomans  int64                              `json:"totalTomans"`
	BudgetTomans int64                              `json:"budgetTomans"`
	ShortTomans  int64                              `json:"shortTomans"` // >0 when over budget
	Passing      bool                               `json:"passing"`
	Failures     []string                           `json:"failures,omitempty"` // rule ids, "budget", "display_output"
	Tips         []string                           `json:"tips"`               // tip ids, never nil
}

var (
	ErrUnavailable = errors.New("suggestion unavailable")  // Digikala or the AI failed
	ErrRateLimited = errors.New("suggestion rate limited") // allow() said no
	// ErrBrandUnavailable means Digikala has no sellable part of the brand
	// the visitor chose for a category.
	ErrBrandUnavailable = errors.New("brand unavailable")
	// ErrChoiceUnavailable means Digikala has no sellable part of the size
	// (memory layout or drive capacity) and brand the visitor chose.
	ErrChoiceUnavailable = errors.New("choice unavailable")
	// ErrAISlow means an AI call on the build path passed its own time limit.
	ErrAISlow = errors.New("ai slow")
)

// MaxAICalls bounds the AI calls of one suggestion, spec reads included.
const MaxAICalls = 24

// Per-call limits inside the request's own limit, so one stalled call cannot
// use the whole request. With low effort the relay answers a pick in 10-14 s;
// a call that stalls gets a twin after hedgeDelay (see hedged).

// The limits are variables so tests can shorten them.
var (
	// pickTimeout bounds one AI call: the pick or one agent loop step. A step
	// that thinks harder can take longer than a pick; a stalled call is
	// rescued by its twin after hedgeDelay, not by this limit.
	pickTimeout = 35 * time.Second
	readTimeout = 12 * time.Second
)

// pickFallbackTime is the least time left that makes the single pick worth
// trying when the agent loop gives no build. The pick takes whatever time is
// left: the relay often answers in 3-10 s right after stalling on another
// call, and the parts' specs are mostly stored, so few reads remain.
var pickFallbackTime = 10 * time.Second

func timeLeft(ctx context.Context) time.Duration {
	if deadline, ok := ctx.Deadline(); ok {
		return time.Until(deadline)
	}
	return time.Duration(1<<63 - 1)
}

// errCapped means MaxAICalls were used; the caller skips optional work.
var errCapped = errors.New("ai call cap reached")

// aiBudget wraps the caller's allow: it grants at most MaxAICalls and
// remembers whether the caller itself said no. It is safe for concurrent use.
type aiBudget struct {
	mu      sync.Mutex
	allow   func() bool
	granted int
	denied  bool
}

func (b *aiBudget) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.denied || b.granted >= MaxAICalls {
		return false
	}
	if !b.allow() {
		b.denied = true
		return false
	}
	b.granted++
	return true
}

func (b *aiBudget) wasDenied() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.denied
}

// Suggester turns a shopping list into a checked, priced build from live
// Digikala searches.
type Suggester struct {
	o Options
}

// NewSuggester builds a Suggester.
func NewSuggester(o Options) *Suggester {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Suggester{o: o}
}

// chat makes one AI call through the budget.
func (s *Suggester) chat(ctx context.Context, calls *aiBudget, msgs []llm.Message) (string, error) {
	if err := calls.start(); err != nil {
		return "", err
	}
	reply, err := s.o.Chat.Chat(ctx, msgs)
	if err != nil {
		return "", unavailable("chat", err)
	}
	return reply, nil
}

// Suggest gathers candidates, has the AI pick once, reads the picked parts'
// specs in parallel, lets Go repair failed checks, and returns the build with
// signed quotes. The pick is the only AI call besides spec reads.
func (s *Suggester) Suggest(ctx context.Context, needs Needs, locale string, allow func() bool) (Result, error) {
	needs, err := needs.Normalize()
	if err != nil {
		return Result{}, err
	}
	needs = nudgeShares(needs)
	calls := &aiBudget{allow: allow}
	cands, err := s.candidates(ctx, needs)
	if err != nil {
		return Result{}, err
	}
	r := &run{s: s, needs: needs, cands: cands, calls: calls, reads: map[readKey]specRead{},
		now: s.o.Now().UTC(), locale: locale}

	if s.o.Parts != nil || s.o.Agent != nil {
		r.preload(ctx)
	}
	if s.o.Agent != nil {
		a, err := r.agent(ctx, s.o.Agent)
		if err == nil {
			return r.result(a), nil
		}
		// The loop gave no build at all. The relay often stalls on the long
		// prompt with tools while it answers the same prompt without tools,
		// so the single pick below is the fallback while there is time for it.
		if !(errors.Is(err, ErrAISlow) || errors.Is(err, ErrUnavailable)) || timeLeft(ctx) < pickFallbackTime {
			return Result{}, err
		}
		log.Printf("interview: agent loop gave no build (%v); trying a single pick", err)
	}

	reply, slow, err := s.pick(ctx, calls, r.pickMessages())
	switch {
	case err != nil && slow:
		return Result{}, fmt.Errorf("%w: pick: %v", ErrAISlow, err)
	case errors.Is(err, errCapped):
		return Result{}, ErrUnavailable
	case err != nil:
		return Result{}, err
	}
	a, err := r.evaluate(ctx, reply)
	if err != nil {
		return Result{}, err
	}
	if s.o.Parts != nil {
		r.enrichSelected(ctx, a)
	}
	if a, err = r.repair(ctx, a); err != nil {
		return Result{}, err
	}
	return r.result(a), nil
}

// pick makes the pick call, trying again when a try passes pickTimeout while
// the request still has time. slow reports that the last try timed out.
func (s *Suggester) pick(ctx context.Context, calls *aiBudget, msgs []llm.Message) (reply string, slow bool, err error) {
	// Low effort halves the pick on the relay without changing what it picks.
	ctx = llm.WithReasoningEffort(ctx, "low")
	return hedged(ctx, calls.start, func(ctx context.Context) (string, error) {
		reply, err := s.o.Chat.Chat(ctx, msgs)
		if err != nil {
			return "", unavailable("chat", err)
		}
		return reply, nil
	})
}

func (r *run) result(a *attempt) Result {
	res := Result{
		Selections:   a.selections,
		Slots:        neededCategories(r.needs),
		Why:          a.why,
		Alternatives: r.alternatives(a),
		Review:       a.review,
		TotalTomans:  a.review.TotalTomans,
		BudgetTomans: r.needs.BudgetTomans,
		Passing:      len(a.failures) == 0,
		Failures:     a.failures,
		Tips:         tips(r.needs, a.review.TotalTomans),
	}
	if over := res.TotalTomans - res.BudgetTomans; over > 0 {
		res.ShortTomans = over
	}
	if r.s.o.Learner != nil {
		for i, sel := range a.selections {
			c := a.picks[res.Slots[i]]
			if read, _ := r.known(c); read.known || !needsRead(c.category) {
				r.s.o.Learner.Learn(specverify.Candidate{
					ProductID: c.product.ID, Category: sel.Category, Title: c.product.Title, Specs: sel.Specs,
				})
			}
		}
	}
	return res
}
