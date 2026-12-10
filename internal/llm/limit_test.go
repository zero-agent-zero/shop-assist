package llm

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The dev relay hangs one call for about 35 s whenever more than 4 are in
// flight (2026-12-10), so the client never sends more than maxInFlight.
func TestAtMostFourCallsInFlight(t *testing.T) {
	var now, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := now.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		now.Add(-1)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}})
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if p := peak.Load(); p > 4 || p < 2 {
		t.Fatalf("peak in flight %d", p)
	}
}

// A call waiting for a free slot gives up when its context ends.
func TestWaitingCallHonoursContext(t *testing.T) {
	for range maxInFlight {
		inFlight <- struct{}{}
	}
	defer func() {
		for range maxInFlight {
			<-inFlight
		}
	}()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := c.Chat(ctx, []Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatal("no error")
	}
}
