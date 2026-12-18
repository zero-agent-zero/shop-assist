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

// The client never has more than maxInFlight calls at the relay.
func TestCallsInFlightAreCapped(t *testing.T) {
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
	if p := peak.Load(); p > maxInFlight || p < 2 {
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

// A call made with a held slot uses it, without waiting for another, and
// only once.
func TestHeldSlotIsUsedOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	ctx, release, err := Hold(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for range maxInFlight - 1 {
		inFlight <- struct{}{}
	}
	defer func() {
		for range maxInFlight - 1 {
			<-inFlight
		}
	}()
	msgs := []Message{{Role: "user", Content: "hi"}}
	if _, err := c.Chat(ctx, msgs); err != nil {
		t.Fatalf("held call: %v", err)
	}
	short, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := c.Chat(short, msgs); err == nil {
		t.Fatal("a second call used the held slot")
	}
}
