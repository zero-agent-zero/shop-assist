package llm

import (
	"context"
	"fmt"
)

// maxInFlight caps relay calls in flight across the process. The hangs that
// once set it to 3 came from large plain bodies (see post), not from parallel
// calls: compressed, 36 of 36 calls answered in 5-11 s with 4, 6 and 8 in
// flight (2026-12-13).
const maxInFlight = 6

var inFlight = make(chan struct{}, maxInFlight)

// acquire waits for a free call slot, or for ctx to end.
func acquire(ctx context.Context) (release func(), err error) {
	select {
	case inFlight <- struct{}{}:
		return func() { <-inFlight }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: waiting for a free call: %v", ErrUnavailable, ctx.Err())
	}
}
