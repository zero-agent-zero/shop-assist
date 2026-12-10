package specread

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specparse"
)

// ParserVersion invalidates cached reads when the prompt or parser changes.
const ParserVersion = 4 // Go parses the spec table first.

var (
	ErrRateLimited       = errors.New("spec read rate limited")
	ErrSourceUnavailable = errors.New("product specs unavailable") // the load func failed
	ErrUnavailable       = errors.New("spec read unavailable")     // LLM failed or replied unusably
)

// Chatter sends chat messages to a language model.
type Chatter interface {
	Chat(ctx context.Context, messages []llm.Message) (string, error)
}

// Result is one product's specs for a category.
type Result struct {
	Specs           builder.Specs
	FieldSources    map[string]string
	SourceURL       string
	AIFields        []string // PresentFields(Specs) contributed by the model
	MatchesCategory bool
	Cached          bool
}

// Cached is a stored read.
type Cached struct {
	ProductID       int64
	Title           string
	TitleEn         string
	Category        builder.Category
	Specs           builder.Specs
	FieldSources    map[string]string
	SourceURL       string
	AIFields        []string
	MatchesCategory bool
	Model           string
	ParserVersion   int
	ReadAt          time.Time
}

// Store keeps reads per (product, category).
type Store interface {
	CachedSpecRead(ctx context.Context, productID int64, category builder.Category) (Cached, bool, error)
	SaveSpecRead(ctx context.Context, read Cached) error
}

// WebSource looks up missing fields on manufacturer websites.
type WebSource interface {
	Lookup(context.Context, builder.Category, string, []string) (builder.Specs, string, error)
}

// Options configures a Reader.
type Options struct {
	Chat        Chatter
	Web         WebSource // optional
	Store       Store     // optional
	Model       string
	LoadTimeout time.Duration // default 6s
	ChatTimeout time.Duration // default 25s; the relayed model can take 10-20s
	SaveTimeout time.Duration // default 2s
	Now         func() time.Time
}

// Reader reads product specs through a cache, collapsing identical
// concurrent reads into one.
type Reader struct {
	o       Options
	mu      sync.Mutex
	flights map[string]*flight
	onWait  func() // test hook: called after a caller joins a flight

	cacheTimeout time.Duration // bounds the cache lookup; a timeout is a miss
	webQueue     chan webJob
	queuedWeb    map[string]bool
	webMisses    map[string]time.Time // lookups that found nothing, by flightKey
}

type flight struct {
	done   chan struct{}
	specs  *pricing.ProductSpecs // the loaded table, set once load succeeded
	result Result
	err    error
}

// NewReader builds a Reader.
func NewReader(o Options) *Reader {
	if o.LoadTimeout <= 0 {
		o.LoadTimeout = 6 * time.Second
	}
	if o.ChatTimeout <= 0 {
		o.ChatTimeout = 25 * time.Second
	}
	if o.SaveTimeout <= 0 {
		o.SaveTimeout = 2 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	r := &Reader{o: o, flights: map[string]*flight{}, cacheTimeout: time.Second}
	if o.Web != nil {
		r.webQueue = make(chan webJob, 64)
		r.queuedWeb = make(map[string]bool)
	}
	return r
}

func flightKey(productID int64, category builder.Category) string {
	return fmt.Sprintf("%d/%s", productID, category)
}

// Read returns the category's specs for a product. load fetches the spec
// table on a miss. If the table parser leaves gaps, allow is asked before
// the model call, and false gives ErrRateLimited.
func (r *Reader) Read(ctx context.Context, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (Result, error) {
	if len(builder.CategoryFields(category)) == 0 {
		return Result{MatchesCategory: true}, nil
	}
	return r.readWith(ctx, productID, category, load, allow, false)
}

// ReadWithWeb also tries the optional manufacturer lookup for gaps.
func (r *Reader) ReadWithWeb(ctx context.Context, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool) (Result, error) {
	return r.readWith(ctx, productID, category, load, allow, r.o.Web != nil)
}

func (r *Reader) readWith(ctx context.Context, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool, web bool) (Result, error) {
	if len(builder.CategoryFields(category)) == 0 {
		return Result{MatchesCategory: true}, nil
	}
	stored, title, ok := r.cached(ctx, productID, category)
	if ok {
		stored = r.fromChip(ctx, category, title, stored)
	}
	if ok && (!stored.MatchesCategory || len(Missing(category, stored.Specs)) == 0) {
		return stored, nil
	}
	f, joined := r.join(ctx, productID, category, load, allow, nil, stored, title, web)
	res, err := wait(ctx, f)
	if joined && errors.Is(err, ErrRateLimited) && f.specs != nil {
		// The leader's caller ran out of budget; this caller may still have
		// some. Reuse the loaded table so only allow and the LLM call remain,
		// and collapse with other waiters retrying at the same time. A retry
		// that is rate limited too is final.
		f, _ = r.join(ctx, productID, category, load, allow, f.specs, stored, title, web)
		res, err = wait(ctx, f)
	}
	return res, err
}

// join returns the in-flight read for (productID, category), or starts one;
// joined reports whether the read was already running. A non-nil loaded
// skips load.
func (r *Reader) join(ctx context.Context, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool,
	loaded *pricing.ProductSpecs, stored Result, title string, web bool) (*flight, bool) {
	key := flightKey(productID, category)
	if web {
		key += "/web"
	}
	r.mu.Lock()
	f, joined := r.flights[key]
	if !joined {
		f = r.start(ctx, productID, category, load, allow, loaded, stored, title, web, func() {
			r.mu.Lock()
			delete(r.flights, key)
			r.mu.Unlock()
		})
		r.flights[key] = f
	}
	r.mu.Unlock()
	if joined && r.onWait != nil {
		r.onWait()
	}
	return f, joined
}

func wait(ctx context.Context, f *flight) (Result, error) {
	select {
	case <-ctx.Done():
		return Result{}, ctx.Err()
	case <-f.done:
		return f.result, f.err
	}
}

func (r *Reader) cached(ctx context.Context, productID int64, category builder.Category) (Result, string, bool) {
	if r.o.Store == nil {
		return Result{}, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, r.cacheTimeout)
	defer cancel()
	row, ok, err := r.o.Store.CachedSpecRead(ctx, productID, category)
	if err != nil {
		log.Printf("specread: cache lookup for product %d (%s): %v", productID, category, err)
		return Result{}, "", false
	}
	if !ok || row.ParserVersion < 4 || row.ParserVersion > ParserVersion {
		return Result{}, "", false
	}
	if len(row.AIFields) == 0 {
		row.AIFields = nil
	}
	res := Result{Specs: row.Specs, AIFields: row.AIFields, FieldSources: row.FieldSources, SourceURL: row.SourceURL,
		MatchesCategory: row.MatchesCategory, Cached: true}
	if row.MatchesCategory && len(res.FieldSources) == 0 {
		res.setSources(fieldsOf(row.Specs), "parsed")
		res.setSources(row.AIFields, "table")
	}
	title := row.Title
	if row.TitleEn != "" {
		title += " / " + row.TitleEn
	}
	return res, title, true
}

// start runs one uncached read detached from the caller, so a result that is
// already paid for still reaches the cache when the caller leaves. Waiters get
// the result before it is saved; the flight stays joinable until the save
// ends, so a newcomer during the save shares the result instead of paying for
// another read. A failed read leaves the flight before waiters see it, so a
// rate-limited waiter's retry starts a fresh flight. A panic becomes
// ErrUnavailable.
func (r *Reader) start(ctx context.Context, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool,
	loaded *pricing.ProductSpecs, stored Result, title string, web bool, finish func()) *flight {
	f := &flight{done: make(chan struct{}), specs: loaded}
	base := context.WithoutCancel(ctx)
	go func() {
		published, finished := false, false
		defer func() {
			p := recover()
			if p != nil {
				// The panic value is not logged: it could quote product data.
				log.Printf("specread: read for product %d (%s) panicked", productID, category)
			}
			if !finished {
				finish()
			}
			if !published {
				f.result, f.err = Result{}, ErrUnavailable
				close(f.done)
			}
		}()
		res, row, err := r.read(base, ctx, f, productID, category, load, allow, stored, title, web)
		if err != nil && row != nil {
			r.save(base, *row)
			row = nil
		}
		if row == nil {
			finish()
			finished = true
		}
		f.result, f.err = res, err
		close(f.done)
		published = true
		if row != nil {
			r.save(base, *row)
		}
	}()
	return f
}

// tableFields drops fields Digikala's spec tables do not give: a graphics
// card's board power is never there (card makers list a recommended PSU), so
// asking the model to read it from the table only costs a call.
func tableFields(category builder.Category, fields []string) []string {
	if category != builder.Graphics {
		return fields
	}
	return slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return f == "powerWatts" })
}

// read runs one uncached read for flight f; f.specs is set when load
// succeeded, so a retry can skip it. A non-nil row is the read to cache.
func (r *Reader) read(ctx, request context.Context, f *flight, productID int64, category builder.Category,
	load func(context.Context) (pricing.ProductSpecs, error), allow func() bool, stored Result, title string, web bool) (Result, *Cached, error) {
	if f.specs == nil {
		loadCtx, cancel := context.WithTimeout(ctx, r.o.LoadTimeout)
		loaded, err := load(loadCtx)
		cancel()
		if err != nil {
			log.Printf("specread: load product %d (%s): %v", productID, category, err)
			return Result{}, nil, ErrSourceUnavailable
		}
		f.specs = &loaded
	}
	table := *f.specs
	if table.Title == "" {
		table.Title = title
	}
	parsed, have := specparse.Parse(category, table.Rows)
	res := stored
	res.Cached, res.MatchesCategory = false, true
	res.FieldSources = maps.Clone(res.FieldSources)
	res.setSources(intersection(have, Missing(category, res.Specs)), "parsed")
	res.Specs = fillGaps(res.Specs, parsed)
	res = r.fromChip(ctx, category, table.Title, res)
	// Missing fields go to the maker's site first: inline when the caller
	// can wait for it, else queued so a later read finds them stored.
	if len(Missing(category, res.Specs)) > 0 && r.o.Web != nil {
		job := webJob{productID, category, table.Title, res}
		if web {
			res = r.webLookup(request, job, allow, true)
		} else {
			r.deferWeb(job)
		}
	}
	model := "go"
	// The model reads Digikala's table only for fields a table can hold.
	missing := tableFields(category, Missing(category, res.Specs))
	if len(missing) > 0 {
		if !allow() {
			return Result{}, r.parsedRow(productID, category, res, table), ErrRateLimited
		}
		chatCtx, cancel := context.WithTimeout(ctx, r.o.ChatTimeout)
		reply, err := r.o.Chat.Chat(chatCtx, Prompt(category, table, missing))
		cancel()
		if err != nil {
			log.Printf("specread: chat for product %d (%s): %v", productID, category, err)
			return Result{}, r.parsedRow(productID, category, res, table), ErrUnavailable
		}
		ai, err := Parse(category, reply)
		if err != nil {
			return Result{}, r.parsedRow(productID, category, res, table), ErrUnavailable
		}
		model = r.o.Model
		if !ai.MatchesCategory {
			res = ai
		} else {
			res.Specs = fillGaps(res.Specs, ai.Specs)
			res.setSources(intersection(fieldsOf(ai.Specs), missing), "table")
		}
	}
	res.AIFields = aiFieldsOf(res)
	return res, r.cacheRow(productID, category, res, model, table), nil
}

func (r *Reader) parsedRow(productID int64, category builder.Category, res Result, table pricing.ProductSpecs) *Cached {
	if len(fieldsOf(res.Specs)) == 0 {
		return nil
	}
	res.AIFields = aiFieldsOf(res)
	return r.cacheRow(productID, category, res, "go", table)
}

func (r *Reader) cacheRow(productID int64, category builder.Category, res Result, model string, specs pricing.ProductSpecs) *Cached {
	if r.o.Store == nil || (len(specs.Rows) == 0 && len(fieldsOf(res.Specs)) == 0) {
		return nil
	}
	title, titleEn, _ := strings.Cut(specs.Title, " / ")
	return &Cached{
		Title:           title,
		TitleEn:         titleEn,
		FieldSources:    res.FieldSources,
		SourceURL:       res.SourceURL,
		ProductID:       productID,
		Category:        category,
		Specs:           res.Specs,
		AIFields:        res.AIFields,
		MatchesCategory: res.MatchesCategory,
		Model:           model,
		ParserVersion:   ParserVersion,
		ReadAt:          r.o.Now(),
	}
}

// save stores a read, bounded by SaveTimeout.
func (r *Reader) save(ctx context.Context, row Cached) {
	ctx, cancel := context.WithTimeout(ctx, r.o.SaveTimeout)
	defer cancel()
	if err := r.o.Store.SaveSpecRead(ctx, row); err != nil {
		log.Printf("specread: save product %d (%s): %v", row.ProductID, row.Category, err)
	}
}
