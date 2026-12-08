package aiquota

import (
	"sync"
	"testing"
	"time"
)

func clock(t *time.Time) func() time.Time { return func() time.Time { return *t } }

func TestDailyWindow(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	d := NewDaily(2, clock(&now))
	if !d.Allow() || !d.Allow() {
		t.Fatal("first two calls denied")
	}
	if d.Allow() {
		t.Fatal("third call allowed")
	}
	now = now.Add(23 * time.Hour)
	if d.Allow() {
		t.Fatal("allowed inside the window")
	}
	now = now.Add(time.Hour)
	if !d.Allow() {
		t.Fatal("denied after 24 h")
	}
}

func TestRefund(t *testing.T) {
	now := time.Now()
	d := NewDaily(1, clock(&now))
	d.Allow()
	d.Refund()
	if !d.Allow() {
		t.Fatal("refund did not free the slot")
	}
	d.Refund()
	d.Refund()
	if d.count != 0 {
		t.Errorf("count = %d, want 0 (refund must not go negative)", d.count)
	}
}

func TestBothRefundsFirst(t *testing.T) {
	now := time.Now()
	first, second := NewDaily(5, clock(&now)), NewDaily(1, clock(&now))
	both := Both(first, second)
	if !both() {
		t.Fatal("first call denied")
	}
	if both() {
		t.Fatal("second call allowed past second's limit")
	}
	if first.count != 1 {
		t.Errorf("first count = %d, want 1", first.count)
	}
}

func TestConcurrent(t *testing.T) {
	now := time.Now()
	d := NewDaily(50, clock(&now))
	var mu sync.Mutex
	allowed := 0
	var wg sync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if d.Allow() {
				mu.Lock()
				allowed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if allowed != 50 {
		t.Errorf("allowed = %d, want 50", allowed)
	}
}
