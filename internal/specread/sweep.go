package specread

import (
	"context"
	"log"
	"slices"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// StoredPart is a part to read specs for, with one listing per shop.
type StoredPart struct {
	ID       int64
	Category builder.Category
	Title    string
	Refs     []shop.Ref
	// MakerAsked is true once the maker's site was asked for all its specs.
	MakerAsked bool
}

// PartSource hands out stored parts whose specs are to be read.
type PartSource interface {
	// PartsToRead returns parts not read for every, longest ago first. A part
	// not reported read is returned again after lease.
	PartsToRead(ctx context.Context, every, lease time.Duration, limit int) ([]StoredPart, error)
	PartRead(ctx context.Context, id int64, makerAsked bool) error
}

const (
	sweepStart = time.Minute // lets startup work go first
	sweepNext  = time.Second // between full batches
	sweepEvery = time.Minute
	sweepParts = 40
	sweepAgain = 7 * 24 * time.Hour
	sweepLease = 2 * time.Hour // after a shop or the model did not answer
)

// Sweep reads the specs of stored parts until ctx ends. A search stores every
// part it shows, but only a chosen part's specs are read at once; without this
// the builder's list has nothing to check the others by.
//
// Each part's specs come from its maker's site, which the model is asked to
// search once for all of them; the shops' tables give what the site does not
// have. The tables are read first only because they answer at once: their
// values stand in until the maker's arrive. allow is the background's share of
// the AI budget.
func (r *Reader) Sweep(ctx context.Context, parts PartSource, allow func() bool) {
	wait := sweepStart
	var waiting []pendingPart
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		found, full := r.sweepTables(ctx, parts)
		for _, p := range found {
			if !slices.ContainsFunc(waiting, func(w pendingPart) bool { return w.part.ID == p.part.ID }) {
				waiting = append(waiting, p)
			}
		}
		wait = sweepNext
		if full {
			continue
		}
		// One search at a time, so parts found meanwhile get their tables read.
		if waiting = r.sweepMaker(ctx, parts, waiting, allow); len(waiting) == 0 {
			wait = sweepEvery
		}
	}
}

// pendingPart is a part whose specs the model is still to look for.
type pendingPart struct {
	part StoredPart
	job  webJob
}

func partRead(ctx context.Context, parts PartSource, p StoredPart, makerAsked bool) {
	if err := parts.PartRead(ctx, p.ID, makerAsked); err != nil && ctx.Err() == nil {
		log.Print("specread: could not record a read part")
	}
}

// sweepTables reads the tables of one batch of parts and returns those the
// model is to look for. full reports that more may be waiting.
func (r *Reader) sweepTables(ctx context.Context, parts PartSource) (pending []pendingPart, full bool) {
	list, err := parts.PartsToRead(ctx, sweepAgain, sweepLease, sweepParts)
	if err != nil {
		if ctx.Err() == nil {
			log.Print("specread: could not list stored parts to read")
		}
		return nil, false
	}
	for _, p := range list {
		if ctx.Err() != nil {
			return nil, false
		}
		job, answered := r.readTables(ctx, p)
		job.all = r.o.Web != nil && !p.MakerAsked
		switch {
		case !job.result.MatchesCategory:
			partRead(ctx, parts, p, false)
		case job.all:
			pending = append(pending, pendingPart{p, job}) // no shop is needed to ask the maker
		case !answered:
		case len(Missing(p.Category, job.result.Specs)) == 0:
			partRead(ctx, parts, p, false)
		default:
			pending = append(pending, pendingPart{p, job})
		}
	}
	return pending, len(list) == sweepParts
}

// sweepMaker looks for one waiting part's specs, a part with gaps before one
// the shops' tables already describe, and returns the parts still waiting.
func (r *Reader) sweepMaker(ctx context.Context, parts PartSource, waiting []pendingPart, allow func() bool) []pendingPart {
	if len(waiting) == 0 || ctx.Err() != nil {
		return waiting
	}
	next := max(0, slices.IndexFunc(waiting, func(p pendingPart) bool {
		return len(Missing(p.job.category, p.job.result.Specs)) > 0
	}))
	p := waiting[next]
	if r.readGaps(ctx, p.job, allow) {
		partRead(ctx, parts, p.part, p.job.all)
	}
	return slices.Delete(waiting, next, next+1)
}

// readTables reads the part's table in each shop until no field is missing.
// It is false when no shop answered.
func (r *Reader) readTables(ctx context.Context, p StoredPart) (webJob, bool) {
	job, answered := webJob{category: p.Category, title: p.Title, result: Result{MatchesCategory: true}}, false
	if len(p.Refs) > 0 {
		job.ref = p.Refs[0]
	}
	for _, ref := range p.Refs {
		res, title, err := r.preview(ctx, ref, p.Category, func(ctx context.Context) (shop.ProductSpecs, error) {
			return r.o.Tables.Specs(ctx, ref)
		})
		if err != nil {
			continue
		}
		if !answered {
			job.ref = ref
		}
		answered = true
		job.result = res
		if title != "" {
			job.title = title
		}
		if !res.MatchesCategory || len(Missing(p.Category, res.Specs)) == 0 {
			break
		}
	}
	return job, answered
}

// readGaps has the model find the fields the tables left out. It is false when
// it could not be asked, so the part is read again soon.
func (r *Reader) readGaps(ctx context.Context, job webJob, allow func() bool) bool {
	if r.o.Web != nil {
		return !r.processWeb(ctx, job, allow).unfinished
	}
	_, err := r.Read(ctx, job.ref, job.category, func(ctx context.Context) (shop.ProductSpecs, error) {
		return r.o.Tables.Specs(ctx, job.ref)
	}, allow)
	return err == nil
}
