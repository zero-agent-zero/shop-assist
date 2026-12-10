package llm

import (
	"context"
	"fmt"
)

// maxInFlight caps relay calls in flight across the process: the dev relay
// hangs one call for about 35 s whenever more than 4 are in flight
// (2026-12-10), and a live interview on 2026-12-11 saw one of 4 calls sent
// together hang until its limit while the other 3 answered in 5 s.
const maxInFlight = 3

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
