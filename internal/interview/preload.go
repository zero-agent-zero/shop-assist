package interview

import (
	"context"
	"log"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

const (
	preloadTimeout = 16 * time.Second
	preloadWorkers = 8
)

type pickSpec struct {
	specs   *builder.Specs
	warning string
}

// preload gives the pick what is known without AI: stored specs and what Go
// parses from each candidate's table. A candidate with every field is known;
// the rest stay provisional and get a full read (AI for the gaps) only when
// the pick, the agent's get_specs or repair needs them. AI reads here would
// run several relay calls at once right before the pick, and the relay
// stalls when it gets more than a few at a time (live test, 2026-12-11).
func (r *run) preload(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, preloadTimeout)
	defer cancel()
	queue := make(chan candidate)
	var workers sync.WaitGroup
	for range preloadWorkers {
		workers.Go(func() {
			for c := range queue {
				r.previewCandidate(ctx, c)
			}
		})
	}
	seen := map[readKey]bool{}
send:
	for _, slot := range neededCategories(r.needs) {
		for _, c := range r.cands[slot] {
			key := readKey{c.product.Ref, c.category}
			if seen[key] || !r.requiresRead(c) {
				continue
			}
			seen[key] = true
			select {
			case queue <- c:
			case <-ctx.Done():
				break send
			}
		}
	}
	close(queue)
	workers.Wait()
	r.markPairings()
}

// previewCandidate remembers a candidate's stored and Go-parsed specs.
func (r *run) previewCandidate(ctx context.Context, c candidate) {
	res, err := r.previewSpec(ctx, c)
	if err != nil {
		return // unknown until a read
	}
	if !res.MatchesCategory {
		r.remember(c, specRead{result: res, known: true})
		return
	}
	complete := len(specread.Missing(c.category, res.Specs)) == 0
	r.remember(c, specRead{result: res, known: complete, provisional: !complete})
}

func (r *run) pickSpec(c candidate) pickSpec {
	read, _ := r.known(c)
	specs := withTitleSpecs(read.result.Specs, c.specs)
	var item pickSpec
	if len(builder.PresentFields(specs)) > 0 || specs.IntegratedGraphics != nil {
		item.specs = &specs
	}
	item.warning = r.pairWarnings[readKey{c.product.Ref, c.category}]
	return item
}

var pairingSlots = map[builder.Category][]builder.Category{
	builder.CPU:         {builder.Motherboard, builder.Cooler},
	builder.Motherboard: {builder.CPU, builder.Case, builder.Memory},
	builder.Case:        {builder.Motherboard},
	builder.Cooler:      {builder.CPU},
	builder.Memory:      {builder.Motherboard},
}

func (r *run) markPairings() {
	r.pairWarnings = map[readKey]string{}
	for slot, list := range r.cands {
		for _, c := range list {
			for _, other := range pairingSlots[slot] {
				if r.cannotPair(c, r.cands[other]) {
					r.pairWarnings[readKey{c.product.Ref, c.category}] = "no compatible " + string(other) + " in current shortlist"
					break
				}
			}
		}
	}
	for slot, list := range r.cands {
		var fitting []candidate
		for _, c := range list {
			if r.pairWarnings[readKey{c.product.Ref, c.category}] == "" {
				fitting = append(fitting, c)
			}
		}
		if len(fitting) > 0 {
			r.cands[slot] = fitting
		}
	}
}

func (r *run) cannotPair(c candidate, others []candidate) bool {
	a := r.pickSpec(c).specs
	if a == nil || len(others) == 0 {
		return false
	}
	for _, other := range others {
		b := r.pickSpec(other).specs
		if b == nil {
			return false
		}
		fails := false
		for _, check := range builder.CheckCompatibility([]builder.Selection{{Category: c.category, Specs: *a}, {Category: other.category, Specs: *b}}) {
			if check.Status == builder.StatusMismatch && builder.RuleInvolves(check.Rule, c.category) && builder.RuleInvolves(check.Rule, other.category) {
				fails = true
				break
			}
		}
		if !fails {
			return false
		}
	}
	return true
}

func (r *run) observe(ctx context.Context, slot builder.Category, products []shop.Listing) {
	r.s.observe(ctx, r.needs, slot, products)
}

// checked keeps the products the AI confirmed are the slot's part. Products
// it could not check are dropped too: only checked parts are stored or offered.
// missed reports that the AI could not check some, so an empty result may
// only mean the AI is slow.
func (s *Suggester) checked(ctx context.Context, slot builder.Category, products []shop.Listing) (kept []shop.Listing, missed bool) {
	if s.o.Check == nil || len(products) == 0 {
		return products, false
	}
	kept, unchecked := s.o.Check.Filter(ctx, categoryOf(slot), products)
	return kept, len(unchecked) > 0
}

// observedBrand is the maker stored with search results, when one was chosen.
func observedBrand(n Needs, slot builder.Category) string {
	if m, ok := slotMaker(n, slot); ok {
		return m.id
	}
	return brandFor(n, slot)
}

// observe stores search results, and has the filler look for them in the
// shops that did not show them.
func (s *Suggester) observe(ctx context.Context, needs Needs, slot builder.Category, products []shop.Listing) {
	if s.store(ctx, needs, slot, products) && s.o.Fill != nil {
		s.o.Fill.Enqueue(categoryOf(slot), products)
	}
}

// storeTimeout bounds storing one search's results, up to about 100 listings.
const storeTimeout = 4 * time.Second

// store keeps search results and joins those known to be one part.
func (s *Suggester) store(ctx context.Context, needs Needs, slot builder.Category, products []shop.Listing) bool {
	if s.o.Parts == nil || len(products) == 0 {
		return false
	}
	stored, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	if err := s.o.Parts.ObserveProducts(stored, categoryOf(slot), observedBrand(needs, slot), products); err != nil {
		log.Print("interview: could not store search results")
		return false
	}
	// The match call has its own time limit.
	if s.o.Match != nil {
		s.o.Match.Merge(ctx, categoryOf(slot), products)
	}
	return true
}

type previewReader interface {
	Preview(context.Context, shop.Ref, builder.Category, func(context.Context) (shop.ProductSpecs, error)) (specread.Result, error)
}

func (r *run) previewSpec(ctx context.Context, c candidate) (specread.Result, error) {
	if read, ok := r.known(c); ok && (needsRead(c.category) || r.s.o.Reader == nil) {
		return read.result, nil
	}
	reader, ok := r.s.o.Reader.(previewReader)
	if !ok || r.s.o.Shops == nil {
		return specread.Result{Specs: c.specs, MatchesCategory: true}, nil
	}
	res, err := reader.Preview(ctx, c.product.Ref, c.category, func(ctx context.Context) (shop.ProductSpecs, error) {
		return r.s.o.Shops.Specs(ctx, c.product.Ref)
	})
	res.Specs = withTitleSpecs(res.Specs, c.specs)
	return res, err
}

type webReader interface {
	Enrich(context.Context, shop.Ref, builder.Category, string, specread.Result, func() bool) specread.Result
}

func (r *run) readWeb(ctx context.Context, c candidate) (specRead, error) {
	read, err := r.read(ctx, c)
	if err != nil || !read.known || !read.result.MatchesCategory {
		return read, err
	}
	read.result.Specs = withTitleSpecs(read.result.Specs, c.specs)
	if len(specread.Missing(c.category, read.result.Specs)) == 0 {
		return read, nil
	}
	if reader, ok := r.s.o.Reader.(webReader); ok && r.markWebRead(c) {
		read.result = reader.Enrich(ctx, c.product.Ref, c.category, c.title(), read.result, r.calls.take)
		r.remember(c, read)
	}
	return read, nil
}

func (r *run) markWebRead(c candidate) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := readKey{c.product.Ref, c.category}
	if r.webReads[key] {
		return false
	}
	if r.webReads == nil {
		r.webReads = make(map[readKey]bool)
	}
	r.webReads[key] = true
	return true
}

func (r *run) enrichSelected(ctx context.Context, a *attempt) {
	var group sync.WaitGroup
	for _, c := range a.picks {
		group.Go(func() { _, _ = r.readWeb(ctx, c) })
	}
	group.Wait()
	r.check(a)
}
