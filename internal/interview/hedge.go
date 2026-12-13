package interview

import (
	"context"
	"errors"
	"time"
)

// hedgeDelay is how long an AI call may go unanswered before an identical
// call starts beside it, and another after as long again, hedgeTries in all.
// The relay answers in 3-10 s or, now and then, not at all; a hung call answers
// in seconds when sent again. The first answer wins.
var hedgeDelay = 10 * time.Second

const hedgeTries = 3

type hedgeOutcome[T any] struct {
	value T
	err   error
	slow  bool // the call passed pickTimeout
}

// hedged runs call with a pickTimeout limit and, while it has not answered,
// starts an identical call beside it every hedgeDelay (or when one times out
// sooner), up to hedgeTries calls. start is asked before each call (it takes
// from the AI budget); when it refuses the first call, its error is returned.
// The first success wins and cancels the others. A call that fails fast,
// without timing out, before another has started is returned as is: only
// stalls are hedged. slow reports that the call whose error is returned timed
// out.
func hedged[T any](ctx context.Context, start func() error, call func(context.Context) (T, error)) (T, bool, error) {
	var zero T
	if err := start(); err != nil {
		return zero, false, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan hedgeOutcome[T], hedgeTries)
	launch := func() {
		go func() {
			callCtx, done := context.WithTimeout(ctx, pickTimeout)
			defer done()
			value, err := call(callCtx)
			results <- hedgeOutcome[T]{value, err, err != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded)}
		}()
	}
	launch()
	running, tries := 1, 1
	var refused error // why another call could not start
	another := func() {
		if tries == hedgeTries || refused != nil || ctx.Err() != nil {
			return
		}
		if refused = start(); refused == nil {
			launch()
			running++
			tries++
		}
	}
	timer := time.NewTicker(hedgeDelay)
	defer timer.Stop()
	var last hedgeOutcome[T]
	for running > 0 {
		select {
		case <-timer.C:
			another()
		case out := <-results:
			running--
			if out.err == nil {
				return out.value, false, nil
			}
			last = out
			if tries == 1 && !out.slow {
				return zero, false, out.err
			}
			if out.slow {
				another()
			}
		}
	}
	if errors.Is(refused, ErrRateLimited) {
		return zero, false, refused
	}
	return zero, last.slow, last.err
}

// start takes one AI call from the budget, or says why it cannot.
func (b *aiBudget) start() error {
	if b.take() {
		return nil
	}
	if b.wasDenied() {
		return ErrRateLimited
	}
	return errCapped
}
