package httpapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/partoffers"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
)

const (
	maxQueryRunes = 100
	maxQuoteItems = 10
	// quoteBudget bounds a whole quote request so a slow source cannot hold it
	// past the server's write timeout; items not reached in time are failed.
	quoteBudget = 15 * time.Second
)

// Shops is the shop registry as the price endpoints use it.
type Shops interface {
	Search(ctx context.Context, query string) ([]shop.Listing, []string)
	Listing(ctx context.Context, ref shop.Ref) (shop.Listing, error)
	Specs(ctx context.Context, ref shop.Ref) (shop.ProductSpecs, error)
}

// pagedShops is implemented by a source whose searches have more pages.
type pagedShops interface {
	SearchPage(ctx context.Context, query string, page int) (found []shop.Listing, failed []string, more bool)
}

// maxSearchPage bounds how far one search is followed.
const maxSearchPage = 10

type productRefresher interface {
	ObserveProducts(ctx context.Context, category builder.Category, brand string, listings []shop.Listing) error
	RefreshKnownProducts(context.Context, []shop.Listing) error
	PartIDs(context.Context, []shop.Ref) (map[shop.Ref]int64, error)
}

// cheaperFinder is implemented by a store that knows other offers of a part.
type cheaperFinder interface {
	CheapestOther(ctx context.Context, partID int64, ref shop.Ref) (shop.Ref, int64, bool, error)
}

// cheaper names a stored in-stock offer of the same part that costs less.
type cheaper struct {
	Ref         shop.Ref `json:"ref"`
	Shop        string   `json:"shop"`
	PriceTomans int64    `json:"priceTomans"`
}

// quoteResult is a refreshed offer and, when another shop now sells the same
// part for less, the hint the UI turns into a switch button.
type quoteResult struct {
	signedOffer
	Cheaper *cheaper `json:"cheaper,omitempty"`
}

// PartChecker splits search results into the slot's parts and those it
// could not check; results that are not the slot's part are dropped.
type PartChecker interface {
	Filter(ctx context.Context, category builder.Category, listings []shop.Listing) (kept, unchecked []shop.Listing)
}

// PartMatcher joins the stored parts of listings from different shops that
// are the same product (partmatch.Matcher).
type PartMatcher interface {
	// Decide is false when some pair could not be decided now.
	Decide(ctx context.Context, category builder.Category, listings []shop.Listing) bool
}

// PartFiller finds the shown parts' listings in the shops that did not show
// them (partfill.Filler).
type PartFiller interface {
	Fill(ctx context.Context, category builder.Category, shown []shop.Listing, limit int) []shop.Listing
	// Enqueue leaves the rest to the background.
	Enqueue(category builder.Category, listings []shop.Listing)
	// Later compares the listings again in a few minutes.
	Later(category builder.Category, listings []shop.Listing)
}

// fillParts bounds the parts a search looks up in other shops while the user waits.
const fillParts = 16

// fillBudget bounds that lookup.
const fillBudget = 7 * time.Second

// observeBudget bounds storing one search's results.
const observeBudget = 5 * time.Second

// searchWrite covers a search with its checks, lookups and comparison.
const searchWrite = 45 * time.Second

// knownBudget bounds pricing the shops already known to sell a shown part.
const knownBudget = 4 * time.Second

type prices struct {
	parts productRefresher
	check PartChecker // nil: no AI, so searches store no new parts
	match PartMatcher // nil: parts join only by their title key
	fill  PartFiller  // nil: a part shows only the shops whose search returned it
	*accounts
	source Shops
	signer pricing.Signer
	search *limiter
	offers *limiter // listing a part's stored offers is cheap and shown on every priced part
	quote  *limiter
	now    func() time.Time
}

// signedOffer is an offer plus the token that lets a build selection use it.
// PartID is set when the listing is already stored under a part.
type signedOffer struct {
	Ref    shop.Ref      `json:"ref"`
	Offer  builder.Offer `json:"offer"`
	Token  string        `json:"token"`
	PartID int64         `json:"partId,omitempty"`
}

// RegisterPrices serves shop search and quotes. source == nil means no shop
// is enabled: the endpoints answer 503.
func RegisterPrices(mux *http.ServeMux, source Shops, signer pricing.Signer, origin string, stores ...productRefresher) {
	var store productRefresher
	if len(stores) > 0 {
		store = stores[0]
	}
	RegisterCheckedPrices(mux, source, signer, origin, store, nil, nil, nil)
}

// RegisterCheckedPrices is RegisterPrices with a store and an AI check that
// a slot's search results are that part before they are stored or shown.
func RegisterCheckedPrices(mux *http.ServeMux, source Shops, signer pricing.Signer, origin string, store productRefresher, check PartChecker, match PartMatcher, fill PartFiller) {
	p := &prices{
		parts:    store,
		check:    check,
		accounts: &accounts{origin: origin, clientIP: directClient},
		source:   source,
		signer:   signer,
		search:   newLimiter(30, time.Minute),
		offers:   newLimiter(240, time.Minute),
		quote:    newLimiter(20, time.Minute),
		now:      time.Now,
	}
	p.match, p.fill = match, fill
	mux.HandleFunc("GET /api/prices/search", p.searchProducts)
	mux.HandleFunc("GET /api/prices/offers", p.partOffers)
	mux.HandleFunc("POST /api/prices/quote", p.mutation(p.quoteProducts))
}

// ready reports whether a price request may go on, answering it otherwise.
func (p *prices) ready(w http.ResponseWriter, r *http.Request, l *limiter) bool {
	if p.source == nil {
		apiError(w, http.StatusServiceUnavailable, "shops_disabled")
		return false
	}
	// WithTrustedProxies has already set RemoteAddr to the real client.
	if !l.allow(p.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return false
	}
	return true
}

func (p *prices) sign(ref shop.Ref, o builder.Offer, partIDs map[shop.Ref]int64) signedOffer {
	return signedOffer{Ref: ref, Offer: o, Token: p.signer.Sign(o), PartID: partIDs[ref]}
}

func (p *prices) partIDs(ctx context.Context, refs []shop.Ref) map[shop.Ref]int64 {
	if p.parts == nil || len(refs) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	ids, err := p.parts.PartIDs(ctx, refs)
	if err != nil {
		log.Print("prices: could not look up stored parts")
	}
	return ids
}

func (p *prices) searchProducts(w http.ResponseWriter, r *http.Request) {
	if !p.ready(w, r, p.search) {
		return
	}
	query := normalizeQuery(r.URL.Query().Get("q"))
	if query == "" || utf8.RuneCountInString(query) > maxQueryRunes {
		apiError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	page := 1
	if value := r.URL.Query().Get("page"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxSearchPage {
			apiError(w, http.StatusBadRequest, "invalid_query")
			return
		}
		page = n
	}
	// Comparing the shops can pass the server's default write deadline.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(searchWrite))
	st := newStages()
	defer st.log()
	found, failed, more := p.searchPage(r.Context(), query, page)
	st.mark("search")
	comparing := false
	if len(found) == 0 && len(failed) > 0 {
		apiError(w, http.StatusBadGateway, "shop_unavailable")
		return
	}
	category := builder.Category(r.URL.Query().Get("category"))
	if category != "" && builder.ValidCategory(category) && p.check != nil {
		// A search made for a part's slot drops what the AI says is not that
		// part (phone screens under storage, laptops under CPU) and stores
		// the rest, so the offers of other shops can be offered later.
		// Results the AI could not check are shown, and stored only when their
		// title names the category, a known maker and a model: a relay failure
		// must not hide the other shops' prices.
		// Results whose title surely names the part are looked up in the other
		// shops while the AI checks them all: the two used to take turns.
		early := p.startFill(r.Context(), category, found)
		kept, unchecked := p.check.Filter(r.Context(), category, found)
		st.mark("check")
		unchecked = slices.DeleteFunc(slices.Clone(unchecked), func(l shop.Listing) bool {
			if !partkey.Sure(category, partkey.Title{Fa: l.Title, En: l.TitleEn}) {
				return false
			}
			kept = append(kept, l)
			return true
		})
		// The early lookup stores what it finds: it ends before this request
		// stores its own results, so the two never write the same rows at once.
		early.wait()
		p.observe(r.Context(), category, kept)
		added := early.finish(r.Context(), category, kept)
		comparing = early.cut
		if p.fill != nil {
			p.fill.Enqueue(category, kept)
		}
		st.mark("fill")
		kept = append(kept, added...)
		if p.match != nil && !p.match.Decide(r.Context(), category, kept) && p.fill != nil {
			p.fill.Later(category, kept)
		}
		st.mark("match")
		p.refreshKnown(r.Context(), unchecked)
		found = keepOrder(found, kept, unchecked)
		// What the fill found may be an unchecked result already shown.
		shown := make(map[shop.Ref]bool, len(found))
		for _, l := range found {
			shown[l.Ref] = true
		}
		for _, l := range added {
			if !shown[l.Ref] {
				shown[l.Ref] = true
				found = append(found, l)
			}
		}
	} else {
		p.refreshKnown(r.Context(), found)
	}
	found = append(found, p.knownOffers(r.Context(), found)...)
	st.mark("known")
	now := p.now().UTC()
	refs := make([]shop.Ref, 0, len(found))
	for _, listing := range found {
		refs = append(refs, listing.Ref)
	}
	ids := p.partIDs(r.Context(), refs)
	signed := make([]signedOffer, 0, len(found))
	for _, listing := range found {
		signed = append(signed, p.sign(listing.Ref, pricing.Refresh(nil, listing, now), ids))
	}
	if failed == nil {
		failed = []string{}
	}
	sendJSON(w, http.StatusOK, struct {
		Parts       []partResult `json:"parts"`
		FailedShops []string     `json:"failedShops"`
		HasMore     bool         `json:"hasMore,omitempty"`
		// Comparing: the time ran out before every part was looked up in the
		// other shops. Asking again goes on where this answer stopped.
		Comparing bool `json:"comparing,omitempty"`
	}{groupParts(category, found, signed, ids, p.describe(r.Context(), ids)), failed, more && page < maxSearchPage, comparing})
}

// searchPage asks the shops for one page of results; a source that cannot
// page has only the first.
func (p *prices) searchPage(ctx context.Context, query string, page int) ([]shop.Listing, []string, bool) {
	if paged, ok := p.source.(pagedShops); ok {
		return paged.SearchPage(ctx, query, page)
	}
	if page > 1 {
		return nil, nil, false
	}
	found, failed := p.source.Search(ctx, query)
	return found, failed, false
}

// knownOffers prices the shown parts in the shops known to sell them that
// this search did not return them from, so every shop's price is compared.
func (p *prices) knownOffers(ctx context.Context, found []shop.Listing) []shop.Listing {
	store, ok := p.parts.(partoffers.Store)
	if !ok || len(found) == 0 {
		return nil
	}
	refs := make([]shop.Ref, len(found))
	for i, l := range found {
		refs[i] = l.Ref
	}
	ids := p.partIDs(ctx, refs)
	at := map[int64]int{}
	var parts [][]shop.Listing
	for _, l := range found {
		id := ids[l.Ref]
		if id == 0 {
			continue
		}
		i, ok := at[id]
		if !ok {
			i = len(parts)
			at[id] = i
			parts = append(parts, nil)
		}
		parts[i] = append(parts[i], l)
	}
	live, cancel := context.WithTimeout(ctx, knownBudget)
	defer cancel()
	var added, read []shop.Listing
	for _, o := range slices.Concat(partoffers.Missing(live, store, p.source, parts)...) {
		added = append(added, o.Listing)
		if o.Live {
			read = append(read, o.Listing)
		}
	}
	p.refreshKnown(ctx, read)
	return added
}

// keepOrder returns the listings of all that are in kept or unchecked, in
// the order of all.
func keepOrder(all, kept, unchecked []shop.Listing) []shop.Listing {
	in := make(map[shop.Ref]bool, len(kept)+len(unchecked))
	for _, l := range kept {
		in[l.Ref] = true
	}
	for _, l := range unchecked {
		in[l.Ref] = true
	}
	out := make([]shop.Listing, 0, len(in))
	for _, l := range all {
		if in[l.Ref] {
			out = append(out, l)
		}
	}
	return out
}

// describe loads what the store knows of the parts the search matched.
func (p *prices) describe(ctx context.Context, ids map[shop.Ref]int64) map[int64]builder.PartSummary {
	d, ok := p.parts.(partDescriber)
	if !ok || len(ids) == 0 {
		return nil
	}
	seen := map[int64]bool{}
	var list []int64
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			list = append(list, id)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	out, err := d.PartSummaries(ctx, list)
	if err != nil {
		log.Print("prices: could not describe stored parts")
	}
	return out
}

func (p *prices) quoteProducts(w http.ResponseWriter, r *http.Request) {
	if !p.ready(w, r, p.quote) {
		return
	}
	var input struct {
		Items []struct {
			Ref      shop.Ref `json:"ref"`
			Previous string   `json:"previous"`
		} `json:"items"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if len(input.Items) == 0 || len(input.Items) > maxQuoteItems {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	previous := make([]*builder.Offer, len(input.Items))
	for i, item := range input.Items {
		if item.Previous == "" {
			continue
		}
		offer, err := p.signer.Verify(item.Previous)
		if err != nil || offer.Shop != item.Ref.Shop || offer.ListingID != item.Ref.ID {
			apiError(w, http.StatusBadRequest, "invalid_quote")
			return
		}
		previous[i] = &offer
	}

	ctx, cancel := context.WithTimeout(r.Context(), quoteBudget)
	defer cancel()
	type result struct {
		ref   shop.Ref
		offer builder.Offer
	}
	var results []result
	failed := make([]shop.Ref, 0)
	refreshed := make([]shop.Listing, 0, len(input.Items))
	for i, item := range input.Items {
		listing, err := p.source.Listing(ctx, item.Ref)
		now := p.now().UTC()
		switch {
		case err == nil:
			refreshed = append(refreshed, listing)
			results = append(results, result{item.Ref, pricing.Refresh(previous[i], listing, now)})
		case errors.Is(err, shop.ErrNotFound) && previous[i] != nil:
			results = append(results, result{item.Ref, pricing.Gone(*previous[i], now)})
		default:
			failed = append(failed, item.Ref)
		}
	}
	p.refreshKnown(r.Context(), refreshed)
	refs := make([]shop.Ref, 0, len(results))
	for _, res := range results {
		refs = append(refs, res.ref)
	}
	ids := p.partIDs(r.Context(), refs)
	quotes := make([]quoteResult, 0, len(results))
	for _, res := range results {
		signed := p.sign(res.ref, res.offer, ids)
		quotes = append(quotes, quoteResult{signed, p.cheaperOffer(ctx, signed)})
	}
	sendJSON(w, http.StatusOK, struct {
		Quotes []quoteResult `json:"quotes"`
		Failed []shop.Ref    `json:"failed"`
	}{quotes, failed})
}

// offerLister is implemented by a store that keeps every shop's offer of a part.
type offerLister interface {
	PartOffers(ctx context.Context, ref shop.Ref) ([]builder.Offer, error)
}

// partOffers lists the stored offers of the part a listing belongs to, as last seen: the other
// shops' prices shown beside the one a build uses.
func (p *prices) partOffers(w http.ResponseWriter, r *http.Request) {
	if !p.ready(w, r, p.offers) {
		return
	}
	lister, ok := p.parts.(offerLister)
	ref, err := shop.ParseRef(r.URL.Query().Get("ref"))
	if !ok || err != nil {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	offers, err := lister.PartOffers(ctx, ref)
	if err != nil {
		log.Print("prices: could not list a part's offers")
		apiError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	sendJSON(w, http.StatusOK, struct {
		Offers []builder.Offer `json:"offers"`
	}{offers})
}

// cheaperOffer looks for a stored in-stock offer of the same part that costs
// less than this one (or that sells when this one does not).
func (p *prices) cheaperOffer(ctx context.Context, current signedOffer) *cheaper {
	finder, ok := p.parts.(cheaperFinder)
	if !ok || current.PartID == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	ref, price, found, err := finder.CheapestOther(ctx, current.PartID, current.Ref)
	if err != nil {
		log.Print("prices: could not look up other offers")
		return nil
	}
	o := current.Offer
	if !found || (o.InStock && o.PriceTomans != nil && price >= *o.PriceTomans) {
		return nil
	}
	return &cheaper{Ref: ref, Shop: ref.Shop, PriceTomans: price}
}

func (p *prices) observe(ctx context.Context, category builder.Category, listings []shop.Listing) {
	if p.parts == nil || len(listings) == 0 {
		return
	}
	// What was found is kept although the visitor typed on: the next search
	// for it then knows both shops at once.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observeBudget)
	defer cancel()
	if err := p.parts.ObserveProducts(ctx, category, "", listings); err != nil {
		log.Printf("prices: could not store all searched offers: %v", err)
	}
}

func (p *prices) refreshKnown(ctx context.Context, listings []shop.Listing) {
	if p.parts == nil || len(listings) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := p.parts.RefreshKnownProducts(ctx, listings); err != nil {
		log.Print("prices: could not refresh stored offers")
	}
}

// normalizeQuery turns Persian and Arabic digits into Latin ones and
// collapses whitespace, matching latinDigits in web/src/lib/draft.ts.
func normalizeQuery(value string) string {
	return strings.Join(strings.Fields(latinDigits(value)), " ")
}

func latinDigits(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, value)
}

// stages times the steps of one search for the log.
type stages struct {
	start, last time.Time
	parts       []string
}

func newStages() *stages {
	now := time.Now()
	return &stages{start: now, last: now}
}

func (s *stages) mark(name string) {
	now := time.Now()
	s.parts = append(s.parts, name+"="+now.Sub(s.last).Round(time.Millisecond).String())
	s.last = now
}

func (s *stages) log() {
	log.Printf("prices: search took %s (%s)", time.Since(s.start).Round(time.Millisecond), strings.Join(s.parts, " "))
}

// earlyFill is a lookup of a search's results in the other shops that runs
// while the AI checks them, on the results whose title surely names the part.
type earlyFill struct {
	p        *prices
	deadline time.Time
	from     map[shop.Ref]bool // the results looked up early
	done     chan struct{}
	added    []shop.Listing
	cut      bool // the budget ended before every part was looked up
}

// startFill starts the early lookup; the fill budget counts from now.
func (p *prices) startFill(ctx context.Context, category builder.Category, found []shop.Listing) *earlyFill {
	e := &earlyFill{p: p, deadline: time.Now().Add(fillBudget), from: map[shop.Ref]bool{}, done: make(chan struct{})}
	var sure []shop.Listing
	if p.fill != nil {
		for _, l := range found {
			if !e.from[l.Ref] && partkey.Sure(category, partkey.Title{Fa: l.Title, En: l.TitleEn}) {
				e.from[l.Ref] = true
				sure = append(sure, l)
			}
		}
	}
	if len(sure) == 0 {
		close(e.done)
		return e
	}
	go func() {
		defer close(e.done)
		ctx, cancel := context.WithDeadline(ctx, e.deadline)
		defer cancel()
		e.added = p.fill.Fill(ctx, category, sure, fillParts)
		e.cut = ctx.Err() != nil
	}()
	return e
}

func (e *earlyFill) wait() { <-e.done }

// finish looks up the kept results the early lookup did not take, within
// what is left of the budget, and returns all that was found. When the AI
// dropped a result that was looked up early, only what may be a kept result's
// part is returned: the rest was found for a listing that is not the part.
func (e *earlyFill) finish(ctx context.Context, category builder.Category, kept []shop.Listing) []shop.Listing {
	e.wait()
	if e.p.fill == nil {
		return nil
	}
	in := make(map[shop.Ref]bool, len(kept))
	var rest []shop.Listing
	for _, l := range kept {
		in[l.Ref] = true
		if !e.from[l.Ref] {
			rest = append(rest, l)
		}
	}
	added := e.added
	for ref := range e.from {
		if !in[ref] {
			added = slices.DeleteFunc(slices.Clone(added), func(a shop.Listing) bool {
				return !slices.ContainsFunc(kept, func(k shop.Listing) bool {
					return partkey.Compare(category, partkey.Title{Fa: k.Title, En: k.TitleEn}, partkey.Title{Fa: a.Title, En: a.TitleEn}) != partkey.Different
				})
			})
			break
		}
	}
	if limit := fillParts - len(e.from); len(rest) > 0 && limit > 0 && time.Now().Before(e.deadline) {
		ctx, cancel := context.WithDeadline(ctx, e.deadline)
		added = append(added, e.p.fill.Fill(ctx, category, rest, limit)...)
		e.cut = e.cut || ctx.Err() != nil
		cancel()
	} else if len(rest) > 0 && limit > 0 {
		e.cut = true
	}
	return added
}
