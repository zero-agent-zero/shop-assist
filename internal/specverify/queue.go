package specverify

import (
	"context"
	"log"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

const (
	queueCapacity = 32
	seenFor       = 24 * time.Hour
)

// LearnStore stores a verified part.
type LearnStore interface {
	LearnPart(ctx context.Context, part catalog.Part, at time.Time) (bool, error)
}

type seenKey struct {
	product  int64
	category builder.Category
}

// Queue verifies candidates one at a time in the background.
type Queue struct {
	v     *Verifier
	store LearnStore
	allow func() bool
	now   func() time.Time
	ch    chan Candidate

	mu   sync.Mutex
	seen map[seenKey]time.Time // when each candidate was queued
}

// NewQueue builds a Queue. allow is asked before every model turn.
func NewQueue(v *Verifier, store LearnStore, allow func() bool, now func() time.Time) *Queue {
	if now == nil {
		now = time.Now
	}
	return &Queue{v: v, store: store, allow: allow, now: now,
		ch: make(chan Candidate, queueCapacity), seen: map[seenKey]time.Time{}}
}

// Learn queues a candidate. It never blocks: a candidate is dropped when the
// queue is full or the same product and category was queued in the last 24 h.
func (q *Queue) Learn(c Candidate) {
	key := seenKey{c.ProductID, c.Category}
	now := q.now()
	q.mu.Lock()
	defer q.mu.Unlock()
	if at, ok := q.seen[key]; ok && now.Sub(at) < seenFor {
		return
	}
	select {
	case q.ch <- c:
		for k, at := range q.seen {
			if now.Sub(at) >= seenFor {
				delete(q.seen, k)
			}
		}
		q.seen[key] = now
	default:
	}
}

// Run works through the queue until ctx ends.
func (q *Queue) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-q.ch:
			q.process(ctx, c)
		}
	}
}

func (q *Queue) process(ctx context.Context, c Candidate) {
	part, ok, err := q.v.Verify(ctx, c, q.allow)
	if err != nil {
		log.Printf("specverify: product %d: verify failed", c.ProductID)
		return
	}
	if !ok {
		return
	}
	at := q.now()
	part.LearnedAt = &at
	if _, err := q.store.LearnPart(ctx, part, at); err != nil {
		log.Printf("specverify: product %d: store failed", c.ProductID)
	}
}
