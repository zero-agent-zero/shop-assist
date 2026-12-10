package interview

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func shortHedge(t *testing.T, delay, timeout time.Duration) {
	t.Helper()
	oldDelay, oldTimeout := hedgeDelay, pickTimeout
	hedgeDelay, pickTimeout = delay, timeout
	t.Cleanup(func() { hedgeDelay, pickTimeout = oldDelay, oldTimeout })
}

func allowAll() func() error { return func() error { return nil } }

func TestHedgedFastAnswerMakesOneCall(t *testing.T) {
	shortHedge(t, 50*time.Millisecond, time.Second)
	var calls atomic.Int32
	got, slow, err := hedged(context.Background(), allowAll(), func(context.Context) (string, error) {
		calls.Add(1)
		return "ok", nil
	})
	if got != "ok" || slow || err != nil || calls.Load() != 1 {
		t.Fatalf("got %q slow %v err %v calls %d", got, slow, err, calls.Load())
	}
}

func TestHedgedStallGetsTwinAndTwinWins(t *testing.T) {
	shortHedge(t, 30*time.Millisecond, 2*time.Second)
	var calls atomic.Int32
	var firstCancelled atomic.Bool
	started := time.Now()
	got, _, err := hedged(context.Background(), allowAll(), func(ctx context.Context) (string, error) {
		if calls.Add(1) == 1 {
			<-ctx.Done() // the stalled call
			firstCancelled.Store(true)
			return "", ctx.Err()
		}
		return "twin", nil
	})
	if got != "twin" || err != nil || calls.Load() != 2 {
		t.Fatalf("got %q err %v calls %d", got, err, calls.Load())
	}
	if time.Since(started) > time.Second {
		t.Fatalf("waited for the stalled call: %v", time.Since(started))
	}
	time.Sleep(20 * time.Millisecond)
	if !firstCancelled.Load() {
		t.Fatal("stalled call was not cancelled")
	}
}

func TestHedgedFastFailureIsNotHedged(t *testing.T) {
	shortHedge(t, 50*time.Millisecond, time.Second)
	boom := errors.New("bad request")
	var calls atomic.Int32
	_, slow, err := hedged(context.Background(), allowAll(), func(context.Context) (string, error) {
		calls.Add(1)
		return "", boom
	})
	time.Sleep(80 * time.Millisecond)
	if !errors.Is(err, boom) || slow || calls.Load() != 1 {
		t.Fatalf("err %v slow %v calls %d", err, slow, calls.Load())
	}
}

func TestHedgedTimeoutBeforeDelayStartsTwin(t *testing.T) {
	shortHedge(t, time.Second, 20*time.Millisecond)
	var calls atomic.Int32
	got, _, err := hedged(context.Background(), allowAll(), func(ctx context.Context) (string, error) {
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return "", ctx.Err()
		}
		return "retry", nil
	})
	if got != "retry" || err != nil || calls.Load() != 2 {
		t.Fatalf("got %q err %v calls %d", got, err, calls.Load())
	}
}

func TestHedgedBothTimeOutIsSlow(t *testing.T) {
	shortHedge(t, 10*time.Millisecond, 30*time.Millisecond)
	_, slow, err := hedged(context.Background(), allowAll(), func(ctx context.Context) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	if err == nil || !slow {
		t.Fatalf("err %v slow %v", err, slow)
	}
}

func TestHedgedTwinRespectsBudget(t *testing.T) {
	shortHedge(t, 20*time.Millisecond, time.Second)
	starts := 0
	start := func() error {
		starts++
		if starts > 1 {
			return errCapped
		}
		return nil
	}
	var calls atomic.Int32
	got, _, err := hedged(context.Background(), start, func(context.Context) (string, error) {
		calls.Add(1)
		time.Sleep(60 * time.Millisecond)
		return "late", nil
	})
	if got != "late" || err != nil || calls.Load() != 1 || starts != 2 {
		t.Fatalf("got %q err %v calls %d starts %d", got, err, calls.Load(), starts)
	}
}

func TestHedgedRefusedFirstCall(t *testing.T) {
	_, _, err := hedged(context.Background(), func() error { return ErrRateLimited }, func(context.Context) (string, error) {
		t.Fatal("called without budget")
		return "", nil
	})
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err %v", err)
	}
}
