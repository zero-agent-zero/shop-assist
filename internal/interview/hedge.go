package interview

import (
	"context"
	"errors"
	"time"
)

// hedgeDelay is how long an AI call may go unanswered before an identical
// second call starts beside it. The relay now and then stalls on a request it
// answers in seconds when it is sent again, so a twin finishes long before
// the stalled call's own time limit. The first answer wins.
var hedgeDelay = 12 * time.Second

type hedgeOutcome[T any] struct {
	value T
	err   error
	slow  bool // the call passed pickTimeout
}

// hedged runs call with a pickTimeout limit and, when it has not answered
// after hedgeDelay (or timed out sooner), starts one identical call beside
// it. start is asked before each call (it takes from the AI budget); when it
// refuses the first call, its error is returned. The first success wins and
// cancels the other call. A call that fails fast, without timing out, before
// a twin has started is returned as is: only stalls are hedged. slow reports
// that the call whose error is returned timed out.
func hedged[T any](ctx context.Context, start func() error, call func(context.Context) (T, error)) (T, bool, error) {
	var zero T
	if err := start(); err != nil {
		return zero, false, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan hedgeOutcome[T], 2)
	launch := func() {
		go func() {
			callCtx, done := context.WithTimeout(ctx, pickTimeout)
			defer done()
			value, err := call(callCtx)
			results <- hedgeOutcome[T]{value, err, err != nil && errors.Is(callCtx.Err(), context.DeadlineExceeded)}
		}()
	}
	launch()
	running, twin := 1, false
	var twinErr error
	startTwin := func() {
		twin = true
		if ctx.Err() != nil {
			return
		}
		if twinErr = start(); twinErr == nil {
			launch()
			running++
		}
	}
	timer := time.NewTimer(hedgeDelay)
	defer timer.Stop()
	var last hedgeOutcome[T]
	for running > 0 {
		select {
		case <-timer.C:
			if !twin {
				startTwin()
			}
		case out := <-results:
			running--
			if out.err == nil {
				return out.value, false, nil
			}
			last = out
			switch {
			case !twin && !out.slow:
				return zero, false, out.err
			case !twin:
				startTwin()
			}
		}
	}
	if errors.Is(twinErr, ErrRateLimited) {
		return zero, false, twinErr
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
