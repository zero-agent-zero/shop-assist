package appliance

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/shop"
)

// Shops is the shop registry as this package uses it.
type Shops interface {
	Codes() []string
	SearchPage(ctx context.Context, query string, page int) ([]shop.Listing, []string, bool)
	SearchShop(ctx context.Context, code, query string) ([]shop.Listing, error)
	Listing(ctx context.Context, ref shop.Ref) (shop.Listing, error)
	Specs(ctx context.Context, ref shop.Ref) (shop.ProductSpecs, error)
}

// Offer is one shop's price of a model.
type Offer struct {
	Ref         shop.Ref `json:"ref"`
	Shop        string   `json:"shop"`
	Title       string   `json:"title"`
	URL         string   `json:"url"`
	Image       string   `json:"image,omitempty"`
	PriceTomans *int64   `json:"priceTomans"`
	InStock     bool     `json:"inStock"`
}

// Product is one model with every shop's offer, the cheapest one first.
type Product struct {
	Ref     shop.Ref `json:"ref"` // of its best offer: what a link names it by
	Title   string   `json:"title"`
	Maker   string   `json:"maker,omitempty"` // as the shops write it
	Model   string   `json:"model,omitempty"`
	Size    float64  `json:"size,omitempty"`
	Offers  []Offer  `json:"offers"`
	Missing []string `json:"missing,omitempty"` // shops searched that do not have it
	Price   *int64   `json:"cheapestTomans"`
	facts   Facts
}

// Result is a search's products.
type Result struct {
	Products    []*Product `json:"products"`
	FailedShops []string   `json:"failedShops"`
	HasMore     bool       `json:"hasMore,omitempty"`
	// Comparing: the time ran out before every model was looked up in the
	// other shops; asking again goes on from there.
	Comparing bool `json:"comparing,omitempty"`
}

// Compared is a product with what the shops' tables say of it.
type Compared struct {
	Product
	Facts      []Fact     `json:"facts"`
	Dimensions Dimensions `json:"dimensions"`
}

const (
	// lookupBudget bounds looking a search's models up in the other shops. It is
	// short, as the page shows what is there and asks again for the rest;
	// nothing asks a comparison again, so that takes compareBudget.
	lookupBudget  = 2500 * time.Millisecond
	compareBudget = 6 * time.Second
	lookupWorkers = 4
	// absentFor is how long a shop is not searched again for a model it did not have.
	absentFor = 30 * time.Minute
	maxAbsent = 5000
)

// ErrNone means none of the asked products could be read.
var ErrNone = errors.New("no product found")

// Service answers searches and comparisons.
type Service struct {
	shops Shops
	now   func() time.Time

	mu     sync.Mutex
	absent map[string]time.Time // "shop|kind|maker|code" -> when it had no such model
}

// New builds a Service.
func New(shops Shops) *Service {
	return &Service{shops: shops, now: time.Now, absent: map[string]time.Time{}}
}

// Search returns one page of the kind's products. choice may be the zero
// Choice (any size) and words empty. ok is false when no shop answered.
func (s *Service) Search(ctx context.Context, kind Kind, choice Choice, words string, page int) (Result, bool) {
	out, ok := s.find(ctx, kind, choice, words, page)
	if !ok {
		return out, false
	}
	out.Comparing = s.lookup(ctx, kind, out.Products, out.FailedShops, lookupBudget)
	out.Products = slices.DeleteFunc(out.Products, func(p *Product) bool { return !choice.holds(p) })
	forSaleFirst(out.Products)
	return out, true
}

// Candidates returns the kind's products for sale as the shops' searches give
// them, without looking each model up in the other shops. ok is false when no
// shop answered.
//
// A maker's Latin name is searched for as well, as the first pages may miss
// it; the products of the others are returned too.
func (s *Service) Candidates(ctx context.Context, kind Kind, choice Choice, maker string) ([]*Product, bool) {
	if name := MakerName(maker); name != "" {
		queries := kind.queries(choice, "")
		choice.Queries = append(slices.Clone(queries), kind.Query+" "+name, queries[0]+" "+name)
	}
	out, ok := s.find(ctx, kind, choice, "", 1)
	return slices.DeleteFunc(out.Products, func(p *Product) bool { return p.Price == nil || p.facts.Used }), ok
}

// Complete looks a candidate up in the shops that did not list it, so that its
// best price is the best of all of them.
func (s *Service) Complete(ctx context.Context, kind Kind, p *Product) {
	s.lookup(ctx, kind, []*Product{p}, nil, compareBudget)
}

// Price is what a listing costs now.
type Price struct {
	Ref         shop.Ref `json:"ref"`
	PriceTomans *int64   `json:"priceTomans"`
	InStock     bool     `json:"inStock"`
}

// Prices reads listings' prices live. What cannot be read is in failed.
func (s *Service) Prices(ctx context.Context, refs []shop.Ref) (prices []Price, failed []shop.Ref) {
	prices, failed = []Price{}, []shop.Ref{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, lookupWorkers)
	for _, ref := range refs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			l, err := s.shops.Listing(ctx, ref)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed = append(failed, ref)
				return
			}
			prices = append(prices, Price{Ref: ref, PriceTomans: l.PriceTomans, InStock: l.InStock && l.PriceTomans != nil})
		})
	}
	wg.Wait()
	return prices, failed
}

// find is one page of the kind's products as the searches return them.
func (s *Service) find(ctx context.Context, kind Kind, choice Choice, words string, page int) (Result, bool) {
	type found struct {
		listings []shop.Listing
		failed   []string
		more     bool
	}
	queries := kind.queries(choice, words)
	answers := make([]found, len(queries))
	var wg sync.WaitGroup
	for i, q := range queries {
		wg.Go(func() {
			a := &answers[i]
			a.listings, a.failed, a.more = s.shops.SearchPage(ctx, q, page)
		})
	}
	wg.Wait()
	out := Result{Products: []*Product{}, FailedShops: []string{}}
	var listings []shop.Listing
	answered := false
	for _, a := range answers {
		listings = append(listings, a.listings...)
		out.HasMore = out.HasMore || a.more
		answered = answered || len(a.failed) < len(s.shops.Codes())
		for _, code := range a.failed {
			if !slices.Contains(out.FailedShops, code) {
				out.FailedShops = append(out.FailedShops, code)
			}
		}
	}
	if !answered {
		return out, false
	}
	out.Products = kind.group(listings)
	// A shop that names no size may still sell the wanted one; it is kept when
	// no other shop's title says otherwise.
	out.Products = slices.DeleteFunc(out.Products, func(p *Product) bool { return !choice.holds(p) })
	forSaleFirst(out.Products)
	return out, true
}

// queries are what the shops are asked for. A visitor's own words are searched
// with the kind's name, since "LG 9" alone finds telephones.
func (k Kind) queries(choice Choice, words string) []string {
	if words == "" {
		if len(choice.Queries) > 0 {
			return choice.Queries
		}
		return []string{k.Query}
	}
	text := plain(words)
	for _, name := range k.names {
		if strings.Contains(text, plain(name)) {
			return []string{words}
		}
	}
	return []string{k.Query + " " + words}
}

// group folds listings into models.
func (k Kind) group(listings []shop.Listing) []*Product {
	products := []*Product{}
	seen := map[shop.Ref]bool{}
	for _, l := range listings {
		if seen[l.Ref] || !k.Is(l.Title) {
			continue
		}
		seen[l.Ref] = true
		f := k.Read(l.Title)
		at := slices.IndexFunc(products, func(p *Product) bool { return k.Same(p.facts, f) })
		if at < 0 {
			at = len(products)
			products = append(products, &Product{facts: f})
		}
		products[at].add(l, f)
	}
	return products
}

// MakerName is how the shops write the maker with the Latin name, "" when we
// know none.
func MakerName(code string) string {
	for _, m := range makers {
		if m.en == code {
			return m.fa
		}
	}
	return ""
}

// MakerCode is the maker's Latin name, "" when the titles name none we know.
func (p *Product) MakerCode() string { return p.facts.Maker }

func (p *Product) has(ref shop.Ref) bool {
	return slices.ContainsFunc(p.Offers, func(o Offer) bool { return o.Ref == ref })
}

// add puts a listing's offer in its place and takes from its title what the
// others left out.
func (p *Product) add(l shop.Listing, f Facts) {
	p.Offers = append(p.Offers, Offer{Ref: l.Ref, Shop: l.Ref.Shop, Title: strings.TrimSpace(l.Title), URL: l.URL, Image: l.Image, PriceTomans: l.PriceTomans, InStock: l.InStock && l.PriceTomans != nil})
	slices.SortStableFunc(p.Offers, func(a, b Offer) int { return byPrice(a.price(), b.price()) })
	if p.facts.Size == 0 {
		p.facts.Size = f.Size
	}
	if p.facts.Maker == "" {
		p.facts.Maker, p.facts.MakerFa = f.Maker, f.MakerFa
	}
	best := p.Offers[0]
	p.Ref, p.Title, p.Price = best.Ref, best.Title, best.price()
	p.Maker, p.Model, p.Size = p.facts.MakerFa, p.facts.Model, p.facts.Size
}

func (o Offer) price() *int64 {
	if !o.InStock {
		return nil
	}
	return o.PriceTomans
}

// byPrice puts the cheapest first and what is not for sale last.
func byPrice(a, b *int64) int {
	switch {
	case a != nil && b != nil:
		return cmp.Compare(*a, *b)
	case a != nil:
		return -1
	case b != nil:
		return 1
	}
	return 0
}

// forSaleFirst keeps the shops' own order, what nobody sells now last.
func forSaleFirst(products []*Product) {
	slices.SortStableFunc(products, func(a, b *Product) int {
		switch {
		case (a.Price == nil) == (b.Price == nil):
			return 0
		case a.Price != nil:
			return -1
		}
		return 1
	})
}

// lookup searches the shops that did not return a model for it by its maker
// and code. It reports whether time ran out before all were looked up.
func (s *Service) lookup(ctx context.Context, kind Kind, products []*Product, down []string, budget time.Duration) (cut bool) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	type job struct {
		p    *Product
		code string
	}
	var jobs []job
	for _, p := range products {
		if p.facts.code == "" {
			continue
		}
		for _, code := range s.shops.Codes() {
			if slices.Contains(down, code) || slices.ContainsFunc(p.Offers, func(o Offer) bool { return o.Shop == code }) {
				continue
			}
			if s.isAbsent(code, kind, p.facts) {
				p.Missing = append(p.Missing, code)
				continue
			}
			jobs = append(jobs, job{p, code})
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, lookupWorkers)
	for _, j := range jobs {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				mu.Lock()
				cut = true
				mu.Unlock()
				return
			}
			query := strings.TrimSpace(strings.Join([]string{kind.Query, j.p.facts.MakerFa, j.p.facts.Model}, " "))
			listings, err := s.shops.SearchShop(ctx, j.code, query)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				cut = cut || ctx.Err() != nil
				return
			}
			got := false
			for _, l := range listings {
				if f := kind.Read(l.Title); l.Ref.Shop == j.code && kind.Is(l.Title) && kind.Same(j.p.facts, f) && !j.p.has(l.Ref) {
					j.p.add(l, f)
					got = true
				}
			}
			if !got {
				j.p.Missing = append(j.p.Missing, j.code)
				s.setAbsent(j.code, kind, j.p.facts)
			}
		})
	}
	wg.Wait()
	return cut
}

func absentKey(code string, kind Kind, f Facts) string {
	return strings.Join([]string{code, kind.Code, f.Maker, f.code}, "|")
}

func (s *Service) isAbsent(code string, kind Kind, f Facts) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.absent[absentKey(code, kind, f)]
	return ok && s.now().Sub(at) < absentFor
}

func (s *Service) setAbsent(code string, kind Kind, f Facts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.absent) >= maxAbsent {
		s.absent = map[string]time.Time{}
	}
	s.absent[absentKey(code, kind, f)] = s.now()
}

// Compare reads the products named by refs live, with their other shops'
// offers and spec tables. What cannot be read is listed in failed.
func (s *Service) Compare(ctx context.Context, kind Kind, refs []shop.Ref) (items []Compared, failed []shop.Ref, err error) {
	read := make([]*Product, len(refs))
	var wg sync.WaitGroup
	for i, ref := range refs {
		wg.Go(func() {
			l, err := s.shops.Listing(ctx, ref)
			if err != nil || !kind.Is(l.Title) {
				return
			}
			p := &Product{facts: kind.Read(l.Title)}
			p.add(l, p.facts)
			read[i] = p
		})
	}
	wg.Wait()
	products := slices.DeleteFunc(slices.Clone(read), func(p *Product) bool { return p == nil })
	s.lookup(ctx, kind, products, nil, compareBudget)
	compared := make([]Compared, len(refs))
	for i, p := range read {
		if p == nil {
			continue
		}
		wg.Go(func() {
			// One table per shop is enough: its listings of a model agree.
			var from []shop.Ref
			for _, o := range p.Offers {
				if !slices.ContainsFunc(from, func(r shop.Ref) bool { return r.Shop == o.Shop }) {
					from = append(from, o.Ref)
				}
			}
			tables := make([][]shop.SpecRow, len(from))
			var each sync.WaitGroup
			for t, ref := range from {
				each.Go(func() {
					if sp, err := s.shops.Specs(ctx, ref); err == nil {
						tables[t] = sp.Rows
					}
				})
			}
			each.Wait()
			compared[i].Facts, compared[i].Dimensions = kind.facts(tables...)
			if compared[i].Facts == nil {
				compared[i].Facts = []Fact{}
			}
		})
	}
	wg.Wait()
	items, failed = []Compared{}, []shop.Ref{}
	for i, p := range read {
		if p == nil {
			failed = append(failed, refs[i])
			continue
		}
		compared[i].Product = *p
		// The link's own listing stays the product's name, whichever shop is cheapest today.
		compared[i].Ref = refs[i]
		items = append(items, compared[i])
	}
	if len(items) == 0 {
		return nil, failed, ErrNone
	}
	return items, failed, nil
}
