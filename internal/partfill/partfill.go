// Package partfill finds a part's listings in the shops that did not show
// it. Each shop ranks a search its own way, and a shop may not return a
// product for a general query that it returns for the product's own title;
// so a part seen in one shop is searched by its title, maker and model in the
// others. Only a listing whose title may be the part is taken (no AI call,
// nothing unrelated stored); the matcher then decides, with the model,
// which of them are the same product, and the store joins their parts.
//
// Fill does this at once for a search the user waits on. Enqueue leaves it
// to Run, a background worker that starts when no work has come in for a
// while, so it never competes with an interview for relay calls.
package partfill

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
)

// Shops asks one shop alone (shop.Registry).
type Shops interface {
	Codes() []string
	SearchShop(ctx context.Context, code, query string) ([]shop.Listing, error)
}

// Store keeps what the searches find.
type Store interface {
	ObserveProducts(ctx context.Context, category builder.Category, brand string, listings []shop.Listing) error
	// PartShops lists, per listing, the shops that already sell its part.
	PartShops(ctx context.Context, refs []shop.Ref) (map[shop.Ref][]string, error)
}

// lonely is implemented by a store that knows which parts one shop alone sells.
type lonely interface {
	// SingleShopListings hands out the listings of parts not compared for
	// every; a part not reported compared is handed out again after lease.
	SingleShopListings(ctx context.Context, every, lease time.Duration, limit int) (map[builder.Category][]shop.Listing, error)
	// PartsCompared records that the listings' parts were looked up and compared.
	PartsCompared(ctx context.Context, refs []shop.Ref) error
}

// Matcher joins the parts of listings that are the same product
// (partmatch.Matcher). Decide is false when some pair got no verdict.
type Matcher interface {
	Decide(ctx context.Context, category builder.Category, listings []shop.Listing) bool
}

// Options configures a Filler.
type Options struct {
	Shops Shops
	Store Store
	Match Matcher // optional: without it the found listings are only stored
	// Chat, when set, lets the background worker ask the model to search a
	// shop with its own queries for a part its title found nothing for.
	Chat        Conversant
	Allow       func() bool   // optional: the daily AI budget
	HuntTimeout time.Duration // per model call, default 20s
	// HuntsPerHour caps the model's searches for products, default 30
	// (each is up to 5 model calls).
	HuntsPerHour int
	Trace        func(format string, args ...any) // optional: the hunts' searches and answers
	Quiet        time.Duration                    // background: idle time before queued work starts, default 15s
	Now          func() time.Time
}

// Filler finds parts in the shops missing from them.
type Filler struct {
	o Options

	mu     sync.Mutex
	asked  map[string]time.Time // "shop|model words" -> when the shop was searched for it
	missed map[string]bool      // "shop|model words" the title search found nothing for
	hunted map[string]time.Time // "shop|model words" -> when the model searched for it
	silent map[shop.Ref]int     // listings whose search a shop did not answer -> how often
	failed time.Time            // last failed model call; hunts pause a minute after it
	hourAt time.Time            // start of the current hunt hour
	hours  int                  // hunts in it

	qmu     sync.Mutex
	holds   int // flows running that need the relay to themselves
	queue   map[builder.Category][]shop.Listing
	queued  map[shop.Ref]bool
	hunts   map[builder.Category][]shop.Listing // picks the model may search for
	huntRef map[shop.Ref]bool
	retries []comparison // comparisons the matcher could not decide yet
	lastAdd time.Time
	wake    chan struct{}
}

// comparison is a part and the other shops' listings found for it, for the
// matcher.
type comparison struct {
	category builder.Category
	listings []shop.Listing
	tries    int
	due      time.Time
}

const (
	// searchTries and searchRetry bound the searches for a listing that a shop
	// does not answer.
	searchTries = 4
	searchRetry = 2 * time.Minute

	// compareRetry is how long after an undecided comparison (the relay
	// failed, or the matcher paused after a failure) it is tried again, at
	// most compareTries times in all.
	compareRetry = 3 * time.Minute
	compareTries = 5
	maxRetries   = 200
)

const (
	maxQueryRunes = 100
	retryAfter    = 30 * time.Minute // before a shop is searched again for a part
	huntRetry     = 24 * time.Hour   // before the model searches a shop again for a part
	maxAsked      = 5000
	maxQueued     = 400

	// sweepEvery is how often stored parts that one shop alone sells are looked
	// up in the others, sweepParts at a time, each at most once per sweepAgain.
	// A part whose comparison did not finish (a restart lost the queue, a shop
	// or the relay did not answer) is taken again after sweepLease, which is
	// longer than retryAfter and the comparison's own retries.
	sweepEvery = 4 * time.Minute
	sweepParts = 40
	sweepAgain = 24 * time.Hour
	sweepLease = 40 * time.Minute
)

// Sweep queues stored parts that only one shop is known to sell, now and then
// every sweepEvery until ctx ends: a part nobody searches for again would otherwise
// keep the result of its first comparison, however that went.
func (f *Filler) Sweep(ctx context.Context) {
	store, ok := f.o.Store.(lonely)
	if !ok || len(f.o.Shops.Codes()) < 2 {
		return
	}
	for {
		found, err := store.SingleShopListings(ctx, sweepAgain, sweepLease, sweepParts)
		if err != nil && ctx.Err() == nil {
			log.Print("partfill: could not list the parts of one shop")
		}
		for category, listings := range found {
			f.Enqueue(category, listings)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(sweepEvery):
		}
	}
}

// New builds a Filler.
func New(o Options) *Filler {
	if o.Quiet <= 0 {
		o.Quiet = 15 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Allow == nil {
		o.Allow = func() bool { return true }
	}
	if o.HuntTimeout <= 0 {
		o.HuntTimeout = 20 * time.Second
	}
	if o.HuntsPerHour <= 0 {
		o.HuntsPerHour = 30
	}
	return &Filler{o: o, asked: map[string]time.Time{}, missed: map[string]bool{}, hunted: map[string]time.Time{}, silent: map[shop.Ref]int{},
		queue: map[builder.Category][]shop.Listing{}, queued: map[shop.Ref]bool{},
		hunts: map[builder.Category][]shop.Listing{}, huntRef: map[shop.Ref]bool{}, wake: make(chan struct{}, 1)}
}

// Fill searches the shops missing from the shown parts (at most limit
// parts, within ctx), stores what it finds and returns it. The caller then
// matches shown and found listings together.
func (f *Filler) Fill(ctx context.Context, category builder.Category, shown []shop.Listing, limit int) []shop.Listing {
	var out []shop.Listing
	seen := map[shop.Ref]bool{}
	for _, l := range shown {
		seen[l.Ref] = true
	}
	for _, t := range f.lookup(ctx, category, shown, limit, 3) {
		for _, l := range t.found {
			if !seen[l.Ref] {
				seen[l.Ref] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// compareWorkers bounds the shop searches and the comparisons Compare has in
// flight.
const compareWorkers = 4

// Compare searches the shops missing from the parts and has the matcher join
// what is the same product, all now: for a build about to be shown. What ctx
// leaves undecided is compared again in the background.
func (f *Filler) Compare(ctx context.Context, parts map[builder.Category][]shop.Listing) {
	if f == nil {
		return
	}
	slots := make(chan struct{}, compareWorkers)
	var wg sync.WaitGroup
	for category, listings := range parts {
		wg.Go(func() {
			for _, t := range f.lookup(ctx, category, listings, len(listings), compareWorkers) {
				if len(t.found) == 0 || f.o.Match == nil {
					continue
				}
				group := append([]shop.Listing{t.from}, withTwins(category, t.from, t.found)...)
				slots <- struct{}{}
				decided := f.o.Match.Decide(ctx, category, group)
				<-slots
				if !decided {
					f.later(category, group, 0)
				}
			}
		})
	}
	wg.Wait()
}

// withTwins leaves out the other listings of a shop that has one whose title
// is surely the part: there is nothing to ask the model about them.
func withTwins(category builder.Category, from shop.Listing, found []shop.Listing) []shop.Listing {
	twin := map[string]bool{}
	for _, l := range found {
		if like(category, from, l) == partkey.Same {
			twin[l.Ref.Shop] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(found), func(l shop.Listing) bool {
		return twin[l.Ref.Shop] && like(category, from, l) != partkey.Same
	})
}

// Enqueue leaves the listings to the background worker.
func (f *Filler) Enqueue(category builder.Category, listings []shop.Listing) {
	if f == nil || len(listings) == 0 {
		return
	}
	f.qmu.Lock()
	for _, l := range listings {
		if l.Ref.IsZero() || f.queued[l.Ref] || len(f.queued) >= maxQueued {
			continue
		}
		f.queued[l.Ref] = true
		f.queue[category] = append(f.queue[category], l)
	}
	f.lastAdd = f.o.Now()
	f.qmu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// Hunt queues a build's parts like Enqueue, and lets the model search the
// shops their titles found nothing in for them with its own queries.
func (f *Filler) Hunt(category builder.Category, listings []shop.Listing) {
	if f == nil || len(listings) == 0 {
		return
	}
	f.qmu.Lock()
	for _, l := range listings {
		if l.Ref.IsZero() || f.huntRef[l.Ref] || len(f.huntRef) >= maxQueued {
			continue
		}
		f.huntRef[l.Ref] = true
		f.hunts[category] = append(f.hunts[category], l)
	}
	f.qmu.Unlock()
	f.Enqueue(category, listings)
}

// Hold keeps the background worker from starting while a flow that must
// answer within a deadline runs; call the returned func when it ends. Work
// already started finishes its current part first.
func (f *Filler) Hold() (release func()) {
	if f == nil {
		return func() {}
	}
	f.qmu.Lock()
	f.holds++
	f.qmu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			f.qmu.Lock()
			f.holds--
			f.lastAdd = f.o.Now()
			f.qmu.Unlock()
			select {
			case f.wake <- struct{}{}:
			default:
			}
		})
	}
}

func (f *Filler) held() bool {
	f.qmu.Lock()
	defer f.qmu.Unlock()
	return f.holds > 0
}

// Run works the queue until ctx ends: once nothing has been queued for the
// quiet time and no flow holds it, each queued part is searched in the shops missing from it and
// compared with what is found, one part at a time.
func (f *Filler) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.wake:
		}
		for {
			f.qmu.Lock()
			wait := f.o.Quiet - f.o.Now().Sub(f.lastAdd)
			if f.holds > 0 {
				wait = f.o.Quiet
			}
			f.qmu.Unlock()
			if wait <= 0 {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
		f.qmu.Lock()
		work, hunts := f.queue, f.hunts
		f.queue, f.hunts = map[builder.Category][]shop.Listing{}, map[builder.Category][]shop.Listing{}
		f.queued, f.huntRef = map[shop.Ref]bool{}, map[shop.Ref]bool{}
		f.qmu.Unlock()
		for category, listings := range work {
			f.work(ctx, category, listings)
		}
		for category, listings := range hunts {
			f.huntAll(ctx, category, listings)
		}
		f.retryComparisons(ctx)
	}
}

func (f *Filler) work(ctx context.Context, category builder.Category, listings []shop.Listing) {
	targets := f.lookup(ctx, category, listings, len(listings), 2)
	f.compare(ctx, category, targets)
	store, ok := f.o.Store.(lonely)
	if !ok || ctx.Err() != nil {
		return
	}
	open := map[shop.Ref]bool{}
	for _, t := range targets {
		if t.open {
			for _, ref := range t.refs {
				open[ref] = true
			}
		}
	}
	var done []shop.Ref
	for _, l := range listings {
		if !open[l.Ref] {
			done = append(done, l.Ref)
		}
	}
	if err := store.PartsCompared(ctx, done); err != nil {
		log.Print("partfill: could not record compared parts")
	}
}

// compare has the matcher compare each part with what its title search found.
func (f *Filler) compare(ctx context.Context, category builder.Category, targets []*target) {
	// A part at a time, so each comparison the model reads is small.
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		if !f.waitUnheld(ctx) {
			return
		}
		if len(t.found) > 0 && f.o.Match != nil {
			if !f.decide(ctx, category, append([]shop.Listing{t.from}, withTwins(category, t.from, t.found)...), 0) {
				t.open = true
			}
		}
	}
}

type target struct {
	words    []string
	category builder.Category
	from     shop.Listing
	have     map[string]bool
	found    []shop.Listing
	refs     []shop.Ref // the listings looked up as this part
	open     bool       // a shop did not answer, or the matcher could not decide
}

// huntAll lets the model search, for each pick, the shops that still do not
// sell it and whose title search found nothing, then has the matcher compare.
func (f *Filler) huntAll(ctx context.Context, category builder.Category, listings []shop.Listing) {
	// The picks' own title search first: it records, with these listings'
	// words, the shops it found nothing in.
	f.compare(ctx, category, f.lookup(ctx, category, listings, len(listings), 2))
	if f.o.Chat == nil || ctx.Err() != nil {
		return
	}
	refs := make([]shop.Ref, len(listings))
	for i, l := range listings {
		refs[i] = l.Ref
	}
	selling, err := f.o.Store.PartShops(ctx, refs)
	if err != nil {
		return
	}
	for _, l := range listings {
		words := partkey.ModelWords(l.TitleEn, l.Title)
		if len(words) == 0 {
			continue
		}
		have := map[string]bool{l.Ref.Shop: true}
		for _, code := range selling[l.Ref] {
			have[code] = true
		}
		var found []shop.Listing
		for _, code := range f.o.Shops.Codes() {
			if have[code] || !f.huntDue(code, words) {
				continue
			}
			if !f.waitUnheld(ctx) {
				return
			}
			got := f.hunt(ctx, category, l, code)
			log.Printf("partfill: model searched %s for a %s pick: %d found", code, category, len(got))
			found = append(found, got...)
		}
		if len(found) > 0 {
			f.store(ctx, category, found)
			if f.o.Match != nil {
				f.decide(ctx, category, append([]shop.Listing{l}, found...), 0)
			}
		}
	}
}

// huntDue reports whether the model may search shop code for the words now:
// the title search found nothing there, the model has not searched for them
// in a day, and the hour's hunts are not used up. It counts the hunt.
func (f *Filler) huntDue(code string, words []string) bool {
	key := code + "|" + strings.Join(words, " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.o.Now()
	if !f.missed[key] {
		return false
	}
	if at, ok := f.hunted[key]; ok && now.Sub(at) < huntRetry {
		return false
	}
	if now.Sub(f.hourAt) >= time.Hour {
		f.hourAt, f.hours = now, 0
	}
	if f.hours >= f.o.HuntsPerHour {
		return false
	}
	f.hours++
	if len(f.hunted) >= maxAsked {
		f.hunted = map[string]time.Time{}
	}
	f.hunted[key] = now
	return true
}

// decide has the matcher compare the listings; when it cannot decide them
// now, it is false and they are queued to be compared again in a few minutes.
func (f *Filler) decide(ctx context.Context, category builder.Category, listings []shop.Listing, tries int) bool {
	if f.o.Match == nil || f.o.Match.Decide(ctx, category, listings) {
		return true
	}
	if ctx.Err() == nil {
		f.later(category, listings, tries)
	}
	return false
}

// Later compares the listings again in a few minutes: for a search whose
// matcher could not decide them while the user waited. The shops are not
// searched again for the same part for a while, so without this what Fill
// found would stay apart until then.
func (f *Filler) Later(category builder.Category, listings []shop.Listing) {
	if f != nil && len(listings) > 1 {
		f.later(category, slices.Clone(listings), 0)
	}
}

// unanswered searches for a listing again in some minutes: a shop's passing
// failure does not say that it has no such part.
func (f *Filler) unanswered(category builder.Category, l shop.Listing) {
	f.mu.Lock()
	if len(f.silent) >= maxAsked {
		f.silent = map[shop.Ref]int{}
	}
	f.silent[l.Ref]++
	tries := f.silent[l.Ref]
	if tries >= searchTries {
		delete(f.silent, l.Ref)
	}
	f.mu.Unlock()
	if tries < searchTries {
		time.AfterFunc(time.Duration(tries)*searchRetry, func() { f.Enqueue(category, []shop.Listing{l}) })
	}
}

// later queues an undecided comparison to be made again in a few minutes.
func (f *Filler) later(category builder.Category, listings []shop.Listing, tries int) {
	if tries+1 >= compareTries {
		log.Printf("partfill: gave up comparing a %s after %d tries", category, tries+1)
		return
	}
	f.qmu.Lock()
	if len(f.retries) < maxRetries {
		f.retries = append(f.retries, comparison{category, listings, tries + 1, f.o.Now().Add(compareRetry)})
	}
	f.qmu.Unlock()
	time.AfterFunc(compareRetry, func() {
		select {
		case f.wake <- struct{}{}:
		default:
		}
	})
}

// retryComparisons compares again what the matcher could not decide.
func (f *Filler) retryComparisons(ctx context.Context) {
	now := f.o.Now()
	var due []comparison
	f.qmu.Lock()
	kept := f.retries[:0]
	for _, c := range f.retries {
		if c.due.After(now) {
			kept = append(kept, c)
		} else {
			due = append(due, c)
		}
	}
	f.retries = kept
	f.qmu.Unlock()
	for _, c := range due {
		if !f.waitUnheld(ctx) {
			return
		}
		f.decide(ctx, c.category, c.listings, c.tries)
	}
}

// waitUnheld waits while an interview holds the filler; false when ctx ended.
func (f *Filler) waitUnheld(ctx context.Context) bool {
	for f.held() {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(f.o.Quiet):
		}
	}
	return ctx.Err() == nil
}

func (f *Filler) store(ctx context.Context, category builder.Category, listings []shop.Listing) {
	store, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := f.o.Store.ObserveProducts(store, category, "", listings); err != nil {
		log.Print("partfill: could not store found listings")
	}
}

// lookup searches, for up to limit parts of the listings, each shop that
// does not sell the part yet, and stores the listings that may be the part.
func (f *Filler) lookup(ctx context.Context, category builder.Category, listings []shop.Listing, limit, workers int) []*target {
	if f == nil || f.o.Shops == nil || f.o.Store == nil || len(listings) == 0 {
		return nil
	}
	codes := f.o.Shops.Codes()
	if len(codes) < 2 {
		return nil
	}
	refs := make([]shop.Ref, len(listings))
	for i, l := range listings {
		refs[i] = l.Ref
	}
	selling, err := f.o.Store.PartShops(ctx, refs)
	if err != nil {
		log.Print("partfill: could not look up parts' shops")
	}
	var targets []*target
	byWords := map[string][]*target{}
	seen := map[shop.Ref]bool{}
	for _, l := range listings {
		seen[l.Ref] = true
		words := partkey.ModelWords(l.TitleEn, l.Title)
		if len(words) == 0 || (len(words) == 1 && len(words[0]) < 3) {
			continue
		}
		key := strings.Join(words, " ")
		// Sizes, kits, laptop and desktop memory can share their Latin words:
		// what one shop sells of one says nothing of another.
		at := slices.IndexFunc(byWords[key], func(t *target) bool {
			return l.Ref == t.from.Ref || like(category, t.from, l) == partkey.Same
		})
		if at < 0 {
			at = len(byWords[key])
			byWords[key] = append(byWords[key], &target{words: words, category: category, from: l, have: map[string]bool{}})
			targets = append(targets, byWords[key][at])
		}
		t := byWords[key][at]
		t.refs = append(t.refs, l.Ref)
		t.have[l.Ref.Shop] = true
		for _, code := range selling[l.Ref] {
			t.have[code] = true
		}
	}
	type job struct {
		t    *target
		code string
	}
	var jobs []job
	var used []*target
	for _, t := range targets {
		if len(used) >= limit {
			break
		}
		var mine []job
		for _, code := range codes {
			if !t.have[code] && f.due(code, t.from.Title) {
				mine = append(mine, job{t, code})
			}
		}
		if len(mine) > 0 {
			jobs = append(jobs, mine...)
			used = append(used, t)
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, workers)
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			found, ok := f.searchFor(ctx, j.t, j.code)
			if !ok {
				log.Printf("partfill: %s did not answer a %s search", j.code, category)
				mu.Lock()
				j.t.open = true
				mu.Unlock()
				f.unanswered(category, j.t.from)
				return
			}
			f.done(j.code, j.t.from.Title)
			kept := false
			defer func() { f.miss(j.code, j.t.words, !kept) }()
			for _, l := range found {
				if l.Ref.Shop != j.code || !mayBe(l, j.t) {
					continue
				}
				kept = true
				// Found for another part too, it still has to be compared with this one.
				mu.Lock()
				if !slices.ContainsFunc(j.t.found, func(o shop.Listing) bool { return o.Ref == l.Ref }) {
					j.t.found = append(j.t.found, l)
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	var all []shop.Listing
	for _, t := range used {
		for _, l := range t.found {
			if !seen[l.Ref] {
				seen[l.Ref] = true
				all = append(all, l)
			}
		}
	}
	if len(all) > 0 {
		f.store(ctx, category, all)
	}
	return used
}

// searchFor searches a shop for the part: by its whole title, then by its
// maker and model alone while nothing that is surely the part was found. A
// look-alike does not end it: shops answer a long title with other models.
// It is false when the shop did not answer.
func (f *Filler) searchFor(ctx context.Context, t *target, code string) ([]shop.Listing, bool) {
	title := t.from.Title
	if utf8.RuneCountInString(title) > maxQueryRunes {
		title = string([]rune(title)[:maxQueryRunes])
	}
	queries := append([]string{title}, partkey.Queries(t.category, partkey.Title{Fa: t.from.Title, En: t.from.TitleEn})...)
	var all []shop.Listing
	for i, query := range queries {
		if i > 0 && query == title {
			continue
		}
		found, err := f.o.Shops.SearchShop(ctx, code, query)
		if err != nil {
			return nil, false
		}
		all = append(all, found...)
		if slices.ContainsFunc(found, func(l shop.Listing) bool {
			return l.Ref.Shop == code && mayBe(l, t) && like(t.category, t.from, l) == partkey.Same
		}) {
			break
		}
	}
	return all, true
}

// like compares two listings by their titles.
func like(category builder.Category, a, b shop.Listing) partkey.Likeness {
	if partkey.SameTitle(a.Title, b.Title) {
		return partkey.Same
	}
	return partkey.Compare(category, partkey.Title{Fa: a.Title, En: a.TitleEn}, partkey.Title{Fa: b.Title, En: b.TitleEn})
}

// mayBe reports whether a found listing may be the part: it is a part of the
// category, and its title names the same maker and model as far as it tells.
func mayBe(l shop.Listing, t *target) bool {
	return partkey.IsKind(t.category, partkey.Title{Fa: l.Title, En: l.TitleEn}) && like(t.category, t.from, l) != partkey.Different
}

func (f *Filler) due(code, title string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, asked := f.asked[code+"|"+title]
	return !asked || f.o.Now().Sub(at) > retryAfter
}

// miss records whether the title search for the words found nothing in shop code.
func (f *Filler) miss(code string, words []string, missed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := code + "|" + strings.Join(words, " ")
	if !missed {
		delete(f.missed, key)
		return
	}
	if len(f.missed) >= maxAsked {
		f.missed = map[string]bool{}
	}
	f.missed[key] = true
}

func (f *Filler) done(code, title string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) >= maxAsked {
		f.asked = map[string]time.Time{}
	}
	f.asked[code+"|"+title] = f.o.Now()
}
