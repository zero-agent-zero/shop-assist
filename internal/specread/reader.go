package specread

import (
	"cmp"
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
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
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

	// WebMissAt is when the maker-site lookup last found nothing, searching
	// the allowed sites WebMissKey names; TableReadAt is when the model last
	// read Digikala's table for the gaps. Both are stored with the part.
	WebMissAt   time.Time
	WebMissKey  string
	TableReadAt time.Time
	// MakerModel is the maker's model name the model read when the titles gave
	// no part key; the store uses it once to match the part.
	MakerModel string

	unfinished bool // the model could not be asked for a missing field
}

// Cached is a stored read.
type Cached struct {
	Ref             shop.Ref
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
	WebMissAt       *time.Time
	WebMissKey      string
	TableReadAt     *time.Time
	MakerModel      string // the model's reading of the maker model name; used once, to match the part
}

// Store keeps reads per (product, category).
type Store interface {
	CachedSpecRead(ctx context.Context, ref shop.Ref, category builder.Category) (Cached, bool, error)
	SaveSpecRead(ctx context.Context, read Cached) error
}

// WebSource looks up missing fields on manufacturer websites.
type WebSource interface {
	Lookup(context.Context, builder.Category, string, []string) (builder.Specs, string, error)
}

// TableSource loads a Digikala product's spec table, for background reads.
type TableSource interface {
	Specs(ctx context.Context, ref shop.Ref) (shop.ProductSpecs, error)
}

// Options configures a Reader.
type Options struct {
	Chat        Chatter
	Web         WebSource   // optional
	Tables      TableSource // optional: lets the background queue read tables
	Store       Store       // optional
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
	domainsKey   string               // fingerprint of the web source's allowed sites
}

type flight struct {
	done   chan struct{}
	specs  *shop.ProductSpecs // the loaded table, set once load succeeded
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
		if keyed, ok := o.Web.(interface{ DomainsKey() string }); ok {
			r.domainsKey = keyed.DomainsKey()
		}
	}
	return r
}

func flightKey(ref shop.Ref, category builder.Category) string {
	return fmt.Sprintf("%s/%s", ref, category)
}

// Read returns the category's specs for a product. load fetches the spec
// table on a miss. If the table parser leaves gaps, allow is asked before
// the model call, and false gives ErrRateLimited.
func (r *Reader) Read(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool) (Result, error) {
	if len(builder.CategoryFields(category)) == 0 {
		return Result{MatchesCategory: true}, nil
	}
	return r.readWith(ctx, ref, category, load, allow, false)
}

// ReadWithWeb also tries the optional manufacturer lookup for gaps.
func (r *Reader) ReadWithWeb(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool) (Result, error) {
	return r.readWith(ctx, ref, category, load, allow, r.o.Web != nil)
}

func (r *Reader) readWith(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool, web bool) (Result, error) {
	if len(builder.CategoryFields(category)) == 0 {
		return Result{MatchesCategory: true}, nil
	}
	stored, title, ok := r.cached(ctx, ref, category)
	if ok {
		stored = r.fromChip(ctx, category, title, stored)
	}
	if ok && (!stored.MatchesCategory || len(Missing(category, stored.Specs)) == 0) {
		return stored, nil
	}
	f, joined := r.join(ctx, ref, category, load, allow, nil, stored, title, web)
	res, err := wait(ctx, f)
	if joined && errors.Is(err, ErrRateLimited) && f.specs != nil {
		// The leader's caller ran out of budget; this caller may still have
		// some. Reuse the loaded table so only allow and the LLM call remain,
		// and collapse with other waiters retrying at the same time. A retry
		// that is rate limited too is final.
		f, _ = r.join(ctx, ref, category, load, allow, f.specs, stored, title, web)
		res, err = wait(ctx, f)
	}
	return res, err
}

// join returns the in-flight read for (ref, category), or starts one;
// joined reports whether the read was already running. A non-nil loaded
// skips load.
func (r *Reader) join(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool,
	loaded *shop.ProductSpecs, stored Result, title string, web bool) (*flight, bool) {
	key := flightKey(ref, category)
	if web {
		key += "/web"
	}
	r.mu.Lock()
	f, joined := r.flights[key]
	if !joined {
		f = r.start(ctx, ref, category, load, allow, loaded, stored, title, web, func() {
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

func (r *Reader) cached(ctx context.Context, ref shop.Ref, category builder.Category) (Result, string, bool) {
	if r.o.Store == nil {
		return Result{}, "", false
	}
	ctx, cancel := context.WithTimeout(ctx, r.cacheTimeout)
	defer cancel()
	row, ok, err := r.o.Store.CachedSpecRead(ctx, ref, category)
	if err != nil {
		log.Printf("specread: cache lookup for %s (%s): %v", ref, category, err)
		return Result{}, "", false
	}
	if !ok || row.ParserVersion < 4 || row.ParserVersion > ParserVersion {
		return Result{}, "", false
	}
	if len(row.AIFields) == 0 {
		row.AIFields = nil
	}
	res := Result{Specs: row.Specs, AIFields: row.AIFields, FieldSources: row.FieldSources, SourceURL: row.SourceURL,
		MatchesCategory: row.MatchesCategory, Cached: true, WebMissKey: row.WebMissKey}
	if row.WebMissAt != nil {
		res.WebMissAt = *row.WebMissAt
	}
	if row.TableReadAt != nil {
		res.TableReadAt = *row.TableReadAt
	}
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
func (r *Reader) start(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool,
	loaded *shop.ProductSpecs, stored Result, title string, web bool, finish func()) *flight {
	f := &flight{done: make(chan struct{}), specs: loaded}
	base := context.WithoutCancel(ctx)
	go func() {
		published, finished := false, false
		defer func() {
			p := recover()
			if p != nil {
				// The panic value is not logged: it could quote product data.
				log.Printf("specread: read for %s (%s) panicked", ref, category)
			}
			if !finished {
				finish()
			}
			if !published {
				f.result, f.err = Result{}, ErrUnavailable
				close(f.done)
			}
		}()
		res, row, err := r.read(base, ctx, f, ref, category, load, allow, stored, title, web)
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

// tableGaps lists the missing fields the model should read from Digikala's
// table: none once a table read ran for this part. A graphics card's board
// power is left to the maker's site (card makers list a recommended PSU, not
// board power), unless that lookup found nothing.
func (r *Reader) tableGaps(category builder.Category, res Result) []string {
	if !res.TableReadAt.IsZero() || !res.MatchesCategory {
		return nil
	}
	fields := Missing(category, res.Specs)
	if category == builder.Graphics && r.o.Web != nil && !r.webMissed(res) {
		fields = slices.DeleteFunc(fields, func(f string) bool { return f == "powerWatts" })
	}
	return fields
}

// readTable asks the model for fields from Digikala's table.
func (r *Reader) readTable(ctx context.Context, ref shop.Ref, category builder.Category,
	table shop.ProductSpecs, res Result, fields []string) (Result, error) {
	// The time limit counts from when the call has a relay slot.
	held, release, err := llm.Hold(ctx)
	if err != nil {
		log.Printf("specread: chat for %s (%s): %v", ref, category, err)
		return res, err
	}
	chatCtx, cancel := context.WithTimeout(held, r.o.ChatTimeout)
	title, titleEn, _ := strings.Cut(table.Title, " / ")
	wantMaker := partkey.Key(string(category), "", titleEn, title) == ""
	reply, err := r.o.Chat.Chat(chatCtx, PromptWithMaker(category, table, fields, wantMaker))
	cancel()
	release()
	if err != nil {
		log.Printf("specread: chat for %s (%s): %v", ref, category, err)
		return res, err
	}
	ai, err := Parse(category, reply)
	if err != nil {
		return res, err
	}
	if !ai.MatchesCategory {
		return ai, nil
	}
	res.Specs = fillGaps(res.Specs, ai.Specs)
	res.FieldSources = maps.Clone(res.FieldSources)
	res.setSources(intersection(fieldsOf(ai.Specs), fields), "table")
	res.TableReadAt = r.o.Now()
	res.MakerModel = cmp.Or(ai.MakerModel, res.MakerModel)
	return res, nil
}

// read runs one uncached read for flight f; f.specs is set when load
// succeeded, so a retry can skip it. A non-nil row is the read to cache.
func (r *Reader) read(ctx, request context.Context, f *flight, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error), allow func() bool, stored Result, title string, web bool) (Result, *Cached, error) {
	if f.specs == nil {
		loadCtx, cancel := context.WithTimeout(ctx, r.o.LoadTimeout)
		loaded, err := load(loadCtx)
		cancel()
		if err != nil {
			log.Printf("specread: load %s (%s): %v", ref, category, err)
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
	res = fromTitle(category, table.Title, res)
	res = r.fromChip(ctx, category, table.Title, res)
	// Missing fields go to the maker's site first: inline when the caller
	// can wait for it, else queued so a later read finds them stored.
	if len(Missing(category, res.Specs)) > 0 && r.o.Web != nil {
		job := webJob{ref: ref, category: category, title: table.Title, result: res}
		if web {
			res = r.webLookup(request, job, allow, true)
		} else {
			r.deferWeb(job)
		}
	}
	model := "go"
	if fields := r.tableGaps(category, res); len(fields) > 0 {
		if !allow() {
			return Result{}, r.parsedRow(ref, category, res, table), ErrRateLimited
		}
		var err error
		if res, err = r.readTable(ctx, ref, category, table, res, fields); err != nil {
			return Result{}, r.parsedRow(ref, category, res, table), ErrUnavailable
		}
		model = r.o.Model
	}
	res.AIFields = aiFieldsOf(res)
	return res, r.cacheRow(ref, category, res, model, table), nil
}

func (r *Reader) parsedRow(ref shop.Ref, category builder.Category, res Result, table shop.ProductSpecs) *Cached {
	if len(fieldsOf(res.Specs)) == 0 {
		return nil
	}
	res.AIFields = aiFieldsOf(res)
	return r.cacheRow(ref, category, res, "go", table)
}

func (r *Reader) cacheRow(ref shop.Ref, category builder.Category, res Result, model string, specs shop.ProductSpecs) *Cached {
	// A part with no specs yet is still stored when a lookup found nothing
	// or the table was read, so neither is repeated.
	if r.o.Store == nil || (len(specs.Rows) == 0 && len(fieldsOf(res.Specs)) == 0 && res.WebMissAt.IsZero() && res.TableReadAt.IsZero()) {
		return nil
	}
	title, titleEn, _ := strings.Cut(specs.Title, " / ")
	return &Cached{
		Title:           title,
		TitleEn:         titleEn,
		FieldSources:    res.FieldSources,
		SourceURL:       res.SourceURL,
		Ref:             ref,
		Category:        category,
		Specs:           res.Specs,
		AIFields:        res.AIFields,
		MatchesCategory: res.MatchesCategory,
		Model:           model,
		ParserVersion:   ParserVersion,
		ReadAt:          r.o.Now(),
		WebMissAt:       timePtr(res.WebMissAt),
		WebMissKey:      res.WebMissKey,
		TableReadAt:     timePtr(res.TableReadAt),
		MakerModel:      res.MakerModel,
	}
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// save stores a read, bounded by SaveTimeout.
func (r *Reader) save(ctx context.Context, row Cached) {
	ctx, cancel := context.WithTimeout(ctx, r.o.SaveTimeout)
	defer cancel()
	if err := r.o.Store.SaveSpecRead(ctx, row); err != nil {
		log.Printf("specread: save %s (%s): %v", row.Ref, row.Category, err)
	}
}
