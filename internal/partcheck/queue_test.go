package partcheck

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// A check that waits behind other calls for longer than its own time limit
// still runs once it has a slot (production, 2026-12-18: a cooler check
// waited 14.6 s of its 15 s, failed, and the interview gave up).
func TestQueuedCheckKeepsItsTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"match\":[1]}"}}]}`)
	}))
	defer srv.Close()
	chat, err := llm.New(llm.Options{BaseURL: srv.URL + "/v1/", APIKey: "test-key", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	var releases []func()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
		_, release, err := llm.Hold(ctx)
		cancel()
		if err != nil {
			break
		}
		releases = append(releases, release)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		for _, release := range releases {
			release()
		}
	}()
	c := New(Options{Chat: chat, Timeout: 30 * time.Millisecond, HedgeDelay: 10 * time.Millisecond})
	kept, unchecked := c.Filter(context.Background(), builder.Cooler, []shop.Listing{{Ref: shop.Ref{Shop: "a", ID: "1"}, Title: "CPU cooler"}})
	if len(kept) != 1 || len(unchecked) != 0 {
		t.Fatalf("kept %d, unchecked %d", len(kept), len(unchecked))
	}
}
