package specread

import (
	"context"
	"maps"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

const webTimeout = 15 * time.Second

type webJob struct {
	productID int64
	category  builder.Category
	title     string
	result    Result
}

// Enrich fills any remaining gaps from the optional web source and persists
// the result. It can reuse a previous table read without asking the model again.
func (r *Reader) Enrich(ctx context.Context, productID int64, category builder.Category, title string, res Result, allow func() bool) Result {
	job := webJob{productID, category, title, res}
	out := r.webLookup(ctx, job, allow, true)
	if len(Missing(category, out.Specs)) < len(Missing(category, res.Specs)) {
		if row := r.cacheRow(productID, category, out, r.o.Model, pricing.ProductSpecs{Title: title}); row != nil {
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
	if len(missing) == 0 || r.recentMiss(job) {
		return res
	}
	if deadline, ok := ctx.Deadline(); canDefer && ok && time.Until(deadline) < webTimeout {
		r.deferWeb(job)
		return res
	}
	if ctx.Err() != nil || !allow() {
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	specs, sourceURL, err := r.o.Web.Lookup(ctx, job.category, job.title, missing)
	if err == nil && sourceURL == "" {
		r.noteMiss(job) // searched and found nothing: no maker page for it
	}
	if err != nil || sourceURL == "" {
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

// webMissTTL is how long a lookup that found nothing is not repeated. A
// part from a brand with no maker page on the allowed list would otherwise
// be searched again on every interview.
const webMissTTL = 24 * time.Hour

func (r *Reader) recentMiss(job webJob) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.webMisses[flightKey(job.productID, job.category)]
	return ok && r.o.Now().Sub(at) < webMissTTL
}

func (r *Reader) noteMiss(job webJob) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.webMisses == nil {
		r.webMisses = make(map[string]time.Time)
	}
	r.webMisses[flightKey(job.productID, job.category)] = r.o.Now()
}

func (r *Reader) deferWeb(job webJob) {
	if r.webQueue == nil || r.recentMiss(job) {
		return
	}
	key := flightKey(job.productID, job.category)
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
			r.processWeb(ctx, job, allow)
		}
	}
}

func (r *Reader) processWeb(ctx context.Context, job webJob, allow func() bool) {
	defer func() {
		r.mu.Lock()
		delete(r.queuedWeb, flightKey(job.productID, job.category))
		r.mu.Unlock()
	}()
	if stored, _, ok := r.cached(ctx, job.productID, job.category); ok {
		if !stored.MatchesCategory {
			return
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
	if len(Missing(job.category, out.Specs)) < len(Missing(job.category, job.result.Specs)) {
		if row := r.cacheRow(job.productID, job.category, out, r.o.Model, pricing.ProductSpecs{Title: job.title}); row != nil {
			r.save(ctx, *row)
		}
	}
}
