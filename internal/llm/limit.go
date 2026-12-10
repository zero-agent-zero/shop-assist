package llm

import (
	"context"
	"fmt"
)

// maxInFlight caps relay calls in flight across the process: the dev relay
// hangs one call for about 35 s whenever more than 4 are in flight
// (2026-12-10).
const maxInFlight = 4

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
