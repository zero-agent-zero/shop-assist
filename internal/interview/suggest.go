package interview

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
	"shop-assist/internal/specverify"
)

// SpecReader reads a shop product's specs (specread.Reader).
type SpecReader interface {
	Read(ctx context.Context, ref shop.Ref, category builder.Category,
		load func(context.Context) (shop.ProductSpecs, error), allow func() bool) (specread.Result, error)
}

// Shops is the shop registry: a fan-out search and a table lookup by listing.
type Shops interface {
	// Search asks every shop; the second result lists the shops that failed.
	Search(ctx context.Context, query string) ([]shop.Listing, []string)
	Specs(ctx context.Context, ref shop.Ref) (shop.ProductSpecs, error)
}

// search is a fan-out search that fails only when no shop answered.
func (s *Suggester) search(ctx context.Context, query string) ([]shop.Listing, error) {
	found, _, err := s.searchShops(ctx, query)
	return found, err
}

// searchShops is search that also names the shops that failed.
func (s *Suggester) searchShops(ctx context.Context, query string) ([]shop.Listing, []string, error) {
	if s.o.Shops == nil {
		return nil, nil, shop.ErrUnavailable
	}
	found, failed := s.o.Shops.Search(ctx, query)
	if len(found) == 0 && len(failed) > 0 {
		return nil, failed, shop.ErrUnavailable
	}
	return found, failed, nil
}

// pagedShops is Shops whose searches go on past the first page (shop.Registry).
type pagedShops interface {
	SearchPage(ctx context.Context, query string, page int) (found []shop.Listing, failed []string, more bool)
}

// searchDeep is searchShops over the first sitePages result pages of every
// shop. A shop's page is fetched whole and holds two of our pages, so even one
// site page gives about twice what Search returns, at no extra cost.
func (s *Suggester) searchDeep(ctx context.Context, query string, sitePages int) ([]shop.Listing, []string, error) {
	paged, ok := s.o.Shops.(pagedShops)
	if !ok {
		return s.searchShops(ctx, query)
	}
	results := make([][]shop.Listing, sitePages)
	var failed []string // the shops that did not answer the first page
	var wg sync.WaitGroup
	for i := range sitePages {
		wg.Go(func() {
			first, down, more := paged.SearchPage(ctx, query, 2*i+1)
			if i == 0 {
				failed = down
			}
			results[i] = first
			if more {
				rest, _, _ := paged.SearchPage(ctx, query, 2*i+2) // from the shop client's cache
				results[i] = append(results[i], rest...)
			}
		})
	}
	wg.Wait()
	seen := map[shop.Ref]bool{}
	var out []shop.Listing
	for _, page := range results {
		for _, l := range page {
			if !seen[l.Ref] {
				seen[l.Ref] = true
				out = append(out, l)
			}
		}
	}
	if len(out) == 0 && len(failed) > 0 {
		return nil, failed, shop.ErrUnavailable
	}
	return out, failed, nil
}

// Learner queues a shop part for background verification.
type Learner interface{ Learn(c specverify.Candidate) }

// Options configures a Suggester.
type PartObserver interface {
	ObserveProducts(context.Context, builder.Category, string, []shop.Listing) error
}

// PartChecker splits search results into a category's parts and those it
// could not check (partcheck.Checker); results that are not the part are dropped.
type PartChecker interface {
	Filter(ctx context.Context, category builder.Category, listings []shop.Listing) (kept, unchecked []shop.Listing)
}

// PartMatcher joins the stored parts of listings from different shops that
// are the same product (partmatch.Matcher).
type PartMatcher interface {
	Merge(ctx context.Context, category builder.Category, listings []shop.Listing)
}

type Options struct {
	Parts PartObserver
	// Match joins the parts of the same product sold by different shops,
	// after search results are stored; nil joins them by title key only.
	Match PartMatcher
	// Fill is told the stored search results, to look for them in the shops
	// that did not show them later, in the background; nil skips that.
	Fill interface {
		Enqueue(category builder.Category, listings []shop.Listing)
		// Hold keeps it from asking the relay until the returned func is called.
		Hold() (release func())
		// Hunt queues the build's parts for the model's own shop searches
		// when their titles find nothing in a shop.
		Hunt(category builder.Category, listings []shop.Listing)
		// Compare looks the parts up now in the shops that did not show them
		// and joins what is the same product, within ctx.
		Compare(ctx context.Context, parts map[builder.Category][]shop.Listing)
	}
	// Check drops search results that are not the slot's part before they
	// are stored or offered; nil keeps them all.
	Check PartChecker
	Agent interface {
		Converse(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error)
	}
	Chat    specread.Chatter
	Shops   Shops
	Reader  SpecReader
	Signer  pricing.Signer
	Learner Learner // may be nil
	Now     func() time.Time
	// Choices keeps what the steps offer, per group, between the background
	// refreshes (RunChoices); nil asks the shops every time. Suggested builds
	// are never stored this way.
	Choices ChoiceStore
	// ChoicesRefresh is how old a stored group may get before the background
	// reads it again, default 12h (twice a day).
	ChoicesRefresh time.Duration
}

// Alternative is a part that may replace a pick without a new mismatch.
type Alternative struct {
	Selection   builder.Selection `json:"selection"`
	DeltaTomans int64             `json:"deltaTomans"`
}

// Result is a suggested build. Every number in it comes from Go.
type Result struct {
	Selections []builder.Selection `json:"selections"` // signed offers, OfferToken set
	// Slots names each selection's build slot, in order: its category, or
	// "storage#1" for a second drive. Why and Alternatives are keyed by slot.
	Slots        []builder.Category                 `json:"slots"`
	Why          map[builder.Category]string        `json:"why"`
	Alternatives map[builder.Category][]Alternative `json:"alternatives"`
	// OtherOffers is what other shops ask for a pick or alternative, keyed by
	// its offer's "<shop>:<listing>". For display only: the offers are unsigned.
	OtherOffers  map[string][]builder.Offer `json:"otherOffers,omitempty"`
	Review       builder.Review             `json:"review"`
	TotalTomans  int64                      `json:"totalTomans"`
	BudgetTomans int64                      `json:"budgetTomans"`
	ShortTomans  int64                      `json:"shortTomans"` // >0 when over budget
	Passing      bool                       `json:"passing"`
	Failures     []string                   `json:"failures,omitempty"` // rule ids, "budget", "display_output"
	// Problem is the AI's own reason, in the visitor's language, why it could
	// not build within the answers; only with a failing build.
	Problem string   `json:"problem,omitempty"`
	Tips    []string `json:"tips"` // tip ids, never nil
}

var (
	ErrUnavailable = errors.New("suggestion unavailable")  // a shop or the AI failed
	ErrRateLimited = errors.New("suggestion rate limited") // allow() said no
	// ErrBrandUnavailable means the shops have no sellable part of the brand
	// the visitor chose for a category.
	ErrBrandUnavailable = errors.New("brand unavailable")
	// ErrChoiceUnavailable means the shops have no sellable part of the size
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
// shop searches.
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
	if s.o.Fill != nil {
		defer s.o.Fill.Hold()()
	}
	calls := &aiBudget{allow: allow}
	found, err := s.candidates(ctx, needs)
	if err != nil {
		return Result{}, err
	}
	current, retired := s.currentPlatforms(needs, found)
	r, err := s.prepare(ctx, calls, needs, current, locale)
	var short *BudgetShortError
	if retired && errors.As(err, &short) {
		// Specs read since made the least build without old platforms dearer
		// than it looked: they are for just such a budget.
		r, err = s.prepare(ctx, calls, needs, found, locale)
	}
	if err != nil {
		return Result{}, err
	}
	r.widenShortlist()
	r.needs, _ = priceTargets(r.needs, r.cands)
	if s.o.Agent != nil {
		a, err := r.agent(ctx, s.o.Agent)
		if err == nil {
			if a, err = r.settle(ctx, a); err != nil {
				return Result{}, err
			}
			res := r.result(a)
			s.huntPicks(res)
			return res, nil
		}
		// The loop gave no build at all. The relay often stalls on the long
		// prompt with tools while it answers the same prompt without tools,
		// so the single pick below is the fallback while there is time for it.
		if !(errors.Is(err, ErrAISlow) || errors.Is(err, ErrUnavailable)) {
			return Result{}, err
		}
		if timeLeft(ctx) < pickFallbackTime {
			return r.withoutAI(ctx, err)
		}
		log.Printf("interview: agent loop gave no build (%v); trying a single pick", err)
	}

	reply, slow, err := s.pick(ctx, calls, r.pickMessages())
	switch {
	case err != nil && slow:
		return r.withoutAI(ctx, fmt.Errorf("%w: pick: %v", ErrAISlow, err))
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
	if a, err = r.settle(ctx, a); err != nil {
		return Result{}, err
	}
	res := r.result(a)
	s.huntPicks(res)
	return res, nil
}

// prepare sets the price targets and shortlists of the parts found, reads the
// specs stored and looked up for them, and checks that the budget covers the
// cheapest build; a *BudgetShortError when it does not.
func (s *Suggester) prepare(ctx context.Context, calls *aiBudget, needs Needs, found map[builder.Category][]candidate, locale string) (*run, error) {
	needs, cands := priceTargets(needs, found)
	if s.o.Fill != nil {
		// Only the shortlist: the searches return hundreds of listings.
		for slot, list := range cands {
			products := make([]shop.Listing, len(list))
			for i, c := range list {
				products[i] = c.product
			}
			s.o.Fill.Enqueue(categoryOf(slot), products)
		}
	}
	r := &run{s: s, needs: needs, cands: cands, found: found, calls: calls, reads: map[readKey]specRead{},
		now: s.o.Now().UTC(), locale: locale}

	r.joinShops(ctx)
	if s.o.Parts != nil || s.o.Agent != nil {
		r.preload(ctx)
	}
	r.previewCheapest(ctx)
	// Priced only now: preload dropped the parts that pair with nothing (an
	// old CPU with no board here), whose low prices would hide a short budget.
	least, cheapestParts := r.cheapestFitting()
	if overMargin(least, needs.BudgetTomans) && !needs.AcceptOver {
		// Another shop may sell these for less: look before saying no.
		r.crossCheck(ctx, cheapestParts)
		least = r.minimumCompatible()
	}
	if overMargin(least, needs.BudgetTomans) && !needs.AcceptOver {
		logCheapest(least, cheapestParts)
		return nil, &BudgetShortError{MinTomans: least}
	}
	return r, nil
}

// logCheapest says which parts a budget was too short for, so a wrong refusal
// can be traced to the part that caused it.
func logCheapest(least int64, parts []candidate) {
	var b strings.Builder
	for _, c := range parts {
		fmt.Fprintf(&b, "; %s %d %s %s", c.slot, c.line(), c.id, c.title())
	}
	log.Printf("interview: budget short, at least %d%s", least, b.String())
}

// withoutAI answers with Go's own balanced build when the AI gave none in
// time: live parts whose sockets and memory are known to fit serve the visitor
// better than an error after a minute and a half. cause is returned when there
// is no such build.
func (r *run) withoutAI(ctx context.Context, cause error) (Result, error) {
	a := r.balanced()
	if a == nil || misfits(a) > 0 || !platformKnown(a) {
		return Result{}, cause
	}
	a, err := r.settle(ctx, a)
	if err != nil {
		return Result{}, err
	}
	log.Printf("interview: built without the AI (%v)", cause)
	res := r.result(a)
	r.s.huntPicks(res)
	return res, nil
}

// huntPicks hands the build's picks and alternatives to the filler, so the
// shops that did not show them are searched for them in the background.
func (s *Suggester) huntPicks(res Result) {
	if s.o.Fill == nil {
		return
	}
	byCategory := map[builder.Category][]shop.Listing{}
	add := func(sel builder.Selection) {
		if o := sel.Offer; o != nil {
			byCategory[sel.Category] = append(byCategory[sel.Category], shop.Listing{
				Ref: shop.Ref{Shop: o.Shop, ID: o.ListingID}, Title: o.Title, URL: o.URL, Image: o.Image,
				PriceTomans: o.PriceTomans, InStock: o.InStock})
		}
	}
	for _, sel := range res.Selections {
		add(sel)
	}
	for _, alts := range res.Alternatives {
		for _, alt := range alts {
			add(alt.Selection)
		}
	}
	for category, listings := range byCategory {
		s.o.Fill.Hunt(category, listings)
	}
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
	if !res.Passing {
		res.Problem = r.problem
	}
	res.OtherOffers = r.otherOffers(res)
	if over := res.TotalTomans - res.BudgetTomans; over > 0 {
		res.ShortTomans = over
	}
	if r.s.o.Learner != nil {
		for i, sel := range a.selections {
			c := a.picks[res.Slots[i]]
			if read, _ := r.known(c); read.known || !needsRead(c.category) {
				r.s.o.Learner.Learn(specverify.Candidate{
					Ref: c.product.Ref, Category: sel.Category, Title: c.product.Title, Specs: sel.Specs,
				})
			}
		}
	}
	return res
}
