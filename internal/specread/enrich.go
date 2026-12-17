package specread

import (
	"context"
	"log"
	"maps"
	"slices"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
	"shop-assist/internal/specparse"
)

const (
	webTimeout = 15 * time.Second
	// makerTimeout bounds the background's one search for all of a part's
	// specs: nobody waits for it.
	makerTimeout = 2 * time.Minute
)

type webJob struct {
	ref      shop.Ref
	category builder.Category
	title    string
	result   Result
	// all asks the maker's site for every field, not only the missing ones;
	// its values then replace the shops'.
	all bool
}

// wanted lists the fields to ask the maker's site for.
func (j webJob) wanted(res Result) []string {
	if !j.all {
		return Missing(j.category, res.Specs)
	}
	return slices.DeleteFunc(specparse.Needed(j.category), func(field string) bool {
		return res.FieldSources[field] == "web"
	})
}

// Enrich fills any remaining gaps from the optional web source and persists
// the result. It can reuse a previous table read without asking the model again.
func (r *Reader) Enrich(ctx context.Context, ref shop.Ref, category builder.Category, title string, res Result, allow func() bool) Result {
	job := webJob{ref: ref, category: category, title: title, result: res}
	out := r.webLookup(ctx, job, allow, true)
	if changed(category, res, out) {
		if row := r.cacheRow(ref, category, out, r.o.Model, shop.ProductSpecs{Title: title}); row != nil {
			r.save(ctx, *row)
		}
	}
	return out
}

func (r *Reader) webLookup(ctx context.Context, job webJob, allow func() bool, canDefer bool) Result {
	res := job.result
	if r.o.Web == nil || !res.MatchesCategory || job.title == "" {
		return res
	}
	res = r.fromChip(ctx, job.category, job.title, res)
	fields := job.wanted(res)
	if len(fields) == 0 || (!job.all && r.webMissed(res)) {
		return res
	}
	if deadline, ok := ctx.Deadline(); canDefer && ok && time.Until(deadline) < webTimeout {
		r.deferWeb(job)
		return res
	}
	if ctx.Err() != nil || !allow() {
		res.unfinished = true
		return res
	}
	timeout := webTimeout
	if job.all {
		timeout = makerTimeout
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	specs, sourceURL, err := r.o.Web.Lookup(lookupCtx, job.category, job.title, fields)
	if err == nil && partkey.Conflict(specparse.FromTitle(job.category, job.title), specs) {
		// The page says otherwise than the part's own name: another model's page.
		log.Printf("specread: %s for %s (%s) is another model's page", sourceURL, job.ref, job.category)
		specs, sourceURL = builder.Specs{}, ""
	}
	if err == nil && sourceURL == "" {
		// Searched and found nothing: no maker page for it. Stored with the
		// part, so the search is not repeated before webMissTTL.
		r.noteMiss(job)
		res.WebMissAt, res.WebMissKey = r.o.Now(), r.domainsKey
	}
	if err != nil || sourceURL == "" {
		res.unfinished = err != nil
		return res
	}
	r.rememberChip(ctx, job.category, job.title, specs, sourceURL)
	res.Specs = fillGaps(specs, res.Specs) // the maker's values first
	res.FieldSources = maps.Clone(res.FieldSources)
	res.setSources(intersection(fieldsOf(specs), fields), "web")
	res.SourceURL = sourceURL
	res.AIFields = aiFieldsOf(res)
	return res
}

// webMissTTL is how long a lookup that found nothing is not repeated, unless
// the allowed sites change. A maker may publish a page later.
const webMissTTL = 30 * 24 * time.Hour

// webMissed reports a recent lookup for the part that found nothing on the
// sites allowed now.
func (r *Reader) webMissed(res Result) bool {
	if !res.WebMissAt.IsZero() && res.WebMissKey == r.domainsKey && r.o.Now().Sub(res.WebMissAt) < webMissTTL {
		return true
	}
	return false
}

func (r *Reader) recentMiss(job webJob) bool {
	if r.webMissed(job.result) {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.webMisses[flightKey(job.ref, job.category)]
	return ok && r.o.Now().Sub(at) < webMissTTL
}

// noteMiss also remembers the miss in memory, for a Reader without a Store.
func (r *Reader) noteMiss(job webJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.webMisses == nil {
		r.webMisses = make(map[string]time.Time)
	}
	r.webMisses[flightKey(job.ref, job.category)] = r.o.Now()
}

// changed reports a result worth storing: fewer gaps, other sources, or a new
// lookup miss or table read.
func changed(category builder.Category, before, after Result) bool {
	return len(Missing(category, after.Specs)) < len(Missing(category, before.Specs)) ||
		!maps.Equal(after.FieldSources, before.FieldSources) ||
		!after.WebMissAt.Equal(before.WebMissAt) || !after.TableReadAt.Equal(before.TableReadAt)
}

func (r *Reader) deferWeb(job webJob) {
	// After a miss the queue still reads Digikala's table, once.
	if r.webQueue == nil || (r.recentMiss(job) && (!job.result.TableReadAt.IsZero() || r.o.Tables == nil)) {
		return
	}
	key := flightKey(job.ref, job.category)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.queuedWeb[key] {
		return
	}
	select {
	case r.webQueue <- job:
		r.queuedWeb[key] = true
	default:
	}
}

// RunWebQueue handles lookups that could not fit the interactive deadline.
func (r *Reader) RunWebQueue(ctx context.Context, allow func() bool) {
	for {
		select {
		case <-ctx.Done():
			return
		case job := <-r.webQueue:
			_ = r.processWeb(ctx, job, allow)
		}
	}
}

func (r *Reader) processWeb(ctx context.Context, job webJob, allow func() bool) Result {
	defer func() {
		r.mu.Lock()
		delete(r.queuedWeb, flightKey(job.ref, job.category))
		r.mu.Unlock()
	}()
	if stored, _, ok := r.cached(ctx, job.ref, job.category); ok {
		if !stored.MatchesCategory {
			return stored
		}
		stored.Specs = fillGaps(stored.Specs, job.result.Specs)
		for field, source := range job.result.FieldSources {
			if stored.FieldSources[field] == "" {
				stored.setSources([]string{field}, source)
			}
		}
		job.result = stored
	}
	out := r.webLookup(ctx, job, allow, false)
	searched := job.all && !out.unfinished
	if len(Missing(job.category, out.Specs)) > 0 && (searched || r.recentMiss(webJob{ref: job.ref, category: job.category, result: out})) {
		out = r.tableFallback(ctx, job, out, allow)
	}
	if changed(job.category, job.result, out) {
		if row := r.cacheRow(job.ref, job.category, out, r.o.Model, shop.ProductSpecs{Title: job.title}); row != nil {
			r.save(ctx, *row)
		}
	}
	return out
}

// tableFallback reads Digikala's own table for a part the maker sites gave
// nothing for: its gaps are then filled from the seller's listing.
func (r *Reader) tableFallback(ctx context.Context, job webJob, res Result, allow func() bool) Result {
	if r.o.Tables == nil || !res.TableReadAt.IsZero() || !res.MatchesCategory {
		return res
	}
	if res.WebMissAt.IsZero() {
		// Missed before the miss was stored (memory only): store it now.
		res.WebMissAt, res.WebMissKey = r.o.Now(), r.domainsKey
	}
	fields := r.tableGaps(job.category, res)
	if len(fields) == 0 {
		return res
	}
	if !allow() {
		res.unfinished = true
		return res
	}
	loadCtx, cancel := context.WithTimeout(ctx, r.o.LoadTimeout)
	table, err := r.o.Tables.Specs(loadCtx, job.ref)
	cancel()
	if err != nil {
		res.unfinished = true
		return res
	}
	if table.Title == "" {
		table.Title = job.title
	}
	out, err := r.readTable(ctx, job.ref, job.category, table, res, fields)
	if err != nil {
		res.unfinished = true
		return res
	}
	out.AIFields = aiFieldsOf(out)
	return out
}
