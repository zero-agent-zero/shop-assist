package specread

import (
	"context"
	"log"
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
}

// PartSource hands out stored parts whose specs are to be read.
type PartSource interface {
	// PartsToRead returns parts not read for every, longest ago first. A part
	// not reported read is returned again after lease.
	PartsToRead(ctx context.Context, every, lease time.Duration, limit int) ([]StoredPart, error)
	PartRead(ctx context.Context, id int64) error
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
// the builder's list has nothing to check the others by. allow is the
// background's share of the AI budget: what the shops' tables and the titles
// say is stored without it.
func (r *Reader) Sweep(ctx context.Context, parts PartSource, allow func() bool) {
	wait := sweepStart
	var gaps []gap
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		// The tables of every part come first: they take no model call, and for
		// most parts they are enough.
		found, full := r.sweepTables(ctx, parts)
		gaps = append(gaps, found...)
		if full {
			wait = sweepNext
			continue
		}
		r.sweepGaps(ctx, parts, gaps, allow)
		gaps, wait = nil, sweepEvery
	}
}

// gap is a part whose tables left fields out.
type gap struct {
	part StoredPart
	job  webJob
}

func partRead(ctx context.Context, parts PartSource, p StoredPart) {
	if err := parts.PartRead(ctx, p.ID); err != nil && ctx.Err() == nil {
		log.Print("specread: could not record a read part")
	}
}

// sweepTables reads the tables of one batch of parts. full reports that more
// may be waiting.
func (r *Reader) sweepTables(ctx context.Context, parts PartSource) (gaps []gap, full bool) {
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
		job, ok := r.readTables(ctx, p)
		switch {
		case !ok:
		case !job.result.MatchesCategory, len(Missing(p.Category, job.result.Specs)) == 0:
			partRead(ctx, parts, p)
		default:
			gaps = append(gaps, gap{p, job})
		}
	}
	return gaps, len(list) == sweepParts
}

func (r *Reader) sweepGaps(ctx context.Context, parts PartSource, gaps []gap, allow func() bool) {
	for _, g := range gaps {
		if ctx.Err() != nil {
			return
		}
		if r.readGaps(ctx, g.job, allow) {
			partRead(ctx, parts, g.part)
		}
	}
}

// readTables reads the part's table in each shop until no field is missing.
// It is false when no shop answered.
func (r *Reader) readTables(ctx context.Context, p StoredPart) (webJob, bool) {
	job, answered := webJob{category: p.Category, title: p.Title}, false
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
