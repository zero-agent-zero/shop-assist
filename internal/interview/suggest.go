package interview

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
	"shop-assist/internal/specverify"
)

// CatalogStore reads the catalog and stores Digikala matches for its parts.
type CatalogStore interface {
	Catalog(ctx context.Context) ([]catalog.Part, error)
	MatchCatalogPart(ctx context.Context, partID string, productID int64) (bool, error)
}

// SpecReader reads a Digikala product's specs (specread.Reader).
type SpecReader interface {
	Read(ctx context.Context, productID int64, category builder.Category,
		load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (specread.Result, error)
}

// Learner queues a Digikala part for background verification.
type Learner interface{ Learn(c specverify.Candidate) }

// Options configures a Suggester.
type Options struct {
	Chat    specread.Chatter
	Catalog CatalogStore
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
	Selections   []builder.Selection                `json:"selections"` // signed quotes, DigikalaToken set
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
)

// MaxAICalls bounds the AI calls of one suggestion, spec reads included.
const MaxAICalls = 12

// errCapped means MaxAICalls were used; the caller skips optional work.
var errCapped = errors.New("ai call cap reached")

// aiBudget wraps the caller's allow: it grants at most MaxAICalls and
// remembers whether the caller itself said no.
type aiBudget struct {
	allow   func() bool
	granted int
	denied  bool
}

func (b *aiBudget) take() bool {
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

// Suggester turns a shopping list into a checked, priced build.
type Suggester struct {
	o       Options
	mu      sync.Mutex
	noMatch map[string]time.Time // catalog part id → skip matching until
}

// NewSuggester builds a Suggester.
func NewSuggester(o Options) *Suggester {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Suggester{o: o, noMatch: map[string]time.Time{}}
}

// chat makes one AI call through the budget.
func (s *Suggester) chat(ctx context.Context, calls *aiBudget, msgs []llm.Message) (string, error) {
	if !calls.take() {
		if calls.denied {
			return "", ErrRateLimited
		}
		return "", errCapped
	}
	reply, err := s.o.Chat.Chat(ctx, msgs)
	if err != nil {
		return "", unavailable("chat", err)
	}
	return reply, nil
}

// Suggest gathers candidates, has the AI pick once (and retry once on a
// failed check), and returns the best attempt with signed quotes.
func (s *Suggester) Suggest(ctx context.Context, needs Needs, locale string, allow func() bool) (Result, error) {
	needs, err := needs.Normalize()
	if err != nil {
		return Result{}, err
	}
	needs = nudgeShares(needs)
	calls := &aiBudget{allow: allow}
	cands, err := s.candidates(ctx, needs, calls)
	if err != nil {
		return Result{}, err
	}
	r := &run{s: s, needs: needs, cands: cands, calls: calls, reads: map[readKey]specRead{},
		now: s.o.Now().UTC(), locale: locale}

	var attempts []*attempt
	var first *attempt
	for try := 0; try < 2; try++ {
		reply, err := s.chat(ctx, calls, r.pickMessages(first))
		var a *attempt
		if err == nil {
			a, err = r.evaluate(ctx, reply)
		}
		if err != nil && try == 1 && first != nil && first.invalid == "" {
			// The retry could not finish (quota, outage), but the first
			// attempt is complete and still usable.
			log.Printf("interview: retry pick: %v", err)
			break
		}
		if err != nil && try == 1 && !errors.Is(err, ErrRateLimited) {
			log.Printf("interview: retry pick: %v", err)
			break
		}
		if err != nil {
			if errors.Is(err, errCapped) {
				err = ErrUnavailable
			}
			return Result{}, err
		}
		attempts = append(attempts, a)
		if a.invalid == "" && len(a.failures) == 0 {
			break
		}
		first = a
	}

	var chosen *attempt
	for _, a := range attempts {
		if a.invalid == "" && (chosen == nil || a.better(chosen)) {
			chosen = a
		}
	}
	if chosen == nil {
		return Result{}, fmt.Errorf("%w: no usable pick", ErrUnavailable)
	}
	return r.result(chosen), nil
}

func (r *run) result(a *attempt) Result {
	res := Result{
		Selections:   a.selections,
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
		for _, sel := range a.selections {
			c := a.picks[sel.Category]
			if read := r.reads[readKey{c.product.ID, c.category}]; c.part == nil && (read.known || len(builder.CategoryFields(c.category)) == 0) {
				r.s.o.Learner.Learn(specverify.Candidate{
					ProductID: c.product.ID, Category: sel.Category, Title: c.product.Title, Specs: sel.Specs,
				})
			}
		}
	}
	return res
}
