package specread

import (
	"context"
	"maps"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

const webTimeout = 15 * time.Second

type webJob struct {
	ref      shop.Ref
	category builder.Category
	title    string
	result   Result
}

// Enrich fills any remaining gaps from the optional web source and persists
// the result. It can reuse a previous table read without asking the model again.
func (r *Reader) Enrich(ctx context.Context, ref shop.Ref, category builder.Category, title string, res Result, allow func() bool) Result {
	job := webJob{ref, category, title, res}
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
	missing := Missing(job.category, res.Specs)
	if len(missing) == 0 || r.webMissed(res) {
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
	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	specs, sourceURL, err := r.o.Web.Lookup(ctx, job.category, job.title, missing)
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
	res.Specs = fillGaps(res.Specs, specs)
	res.FieldSources = maps.Clone(res.FieldSources)
	res.setSources(intersection(fieldsOf(specs), missing), "web")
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

// changed reports a result worth storing: fewer gaps, or a new lookup miss
// or table read.
func changed(category builder.Category, before, after Result) bool {
	return len(Missing(category, after.Specs)) < len(Missing(category, before.Specs)) ||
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
	if len(Missing(job.category, out.Specs)) > 0 && r.recentMiss(webJob{job.ref, job.category, job.title, out}) {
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
