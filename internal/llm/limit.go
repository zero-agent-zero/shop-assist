package llm

import (
	"context"
	"fmt"
	"sync/atomic"
)

// maxInFlight caps relay calls in flight across the process. The hangs that
// once set it to 3 came from large plain bodies (see post), not from parallel
// calls: compressed, 36 of 36 calls answered in 5-11 s with 4, 6 and 8 in
// flight (2026-12-13).
const maxInFlight = 6

var inFlight = make(chan struct{}, maxInFlight)

type heldKey struct{}

// held is a call slot taken by Hold; the first call made with its context
// uses it.
type held struct{ used atomic.Bool }

// Hold waits for a free call slot, or for ctx to end, and returns ctx marked
// so that the first call made with it uses that slot instead of waiting
// again. A caller that limits one call's time sets the limit after Hold, so
// time spent waiting behind other calls does not count against it (an
// interview runs more checks at once than there are slots: 2026-12-18 a
// check waited 14.6 s of its 15 s and failed). release frees the slot; call
// it once the call is done.
func Hold(ctx context.Context) (_ context.Context, release func(), err error) {
	release, err = take(ctx)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(ctx, heldKey{}, &held{}), release, nil
}

// acquire waits for a free call slot, or for ctx to end. A slot Hold took
// for ctx is used once, without waiting.
func acquire(ctx context.Context) (release func(), err error) {
	if h, ok := ctx.Value(heldKey{}).(*held); ok && h.used.CompareAndSwap(false, true) {
		return func() {}, nil
	}
	return take(ctx)
}

func take(ctx context.Context) (release func(), err error) {
	select {
	case inFlight <- struct{}{}:
		return func() { <-inFlight }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: waiting for a free call: %v", ErrUnavailable, ctx.Err())
	}
}
