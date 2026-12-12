package partcheck

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// stallsOnce never answers its first call.
type stallsOnce struct{ calls atomic.Int32 }

func (s *stallsOnce) Chat(ctx context.Context, _ []llm.Message) (string, error) {
	if s.calls.Add(1) == 1 {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return `{"match":[1]}`, nil
}

func TestStalledCheckIsSentAgain(t *testing.T) {
	chat := &stallsOnce{}
	c := New(Options{Chat: chat, HedgeDelay: 10 * time.Millisecond, Timeout: time.Minute})
	kept, unchecked := c.Filter(context.Background(), builder.CPU, []shop.Listing{{Ref: shop.Ref{Shop: "a", ID: "1"}, Title: "CPU"}})
	if len(kept) != 1 || len(unchecked) != 0 || chat.calls.Load() != 2 {
		t.Fatalf("kept %d, unchecked %d, calls %d", len(kept), len(unchecked), chat.calls.Load())
	}
}
