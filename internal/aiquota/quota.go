// Package aiquota holds the server-wide daily budget shared by every feature
// that calls the AI relay.
package aiquota

import (
	"sync"
	"time"
)

const window = 24 * time.Hour

// Daily allows up to limit calls per fixed 24 hour window. It is safe for
// concurrent use.
type Daily struct {
	mu    sync.Mutex
	limit int
	now   func() time.Time
	start time.Time
	count int
}

// NewDaily returns a budget of limit calls per 24 hours, timed by now.
func NewDaily(limit int, now func() time.Time) *Daily {
	return &Daily{limit: limit, now: now}
}

// roll starts a fresh window when the current one has run out. Callers hold mu.
func (d *Daily) roll() {
	if now := d.now(); d.start.IsZero() || now.Sub(d.start) >= window {
		d.start, d.count = now, 0
	}
}

// Allow charges one call and reports whether the budget had room for it.
func (d *Daily) Allow() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.roll()
	if d.count >= d.limit {
		return false
	}
	d.count++
	return true
}

// Refund gives back one call charged in the current window.
func (d *Daily) Refund() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.count > 0 && !d.start.IsZero() && d.now().Sub(d.start) < window {
		d.count--
	}
}

// Both returns a check that charges first, then second, and gives first back
// when second denies, so a denied call costs neither.
func Both(first, second *Daily) func() bool {
	return func() bool {
		if !first.Allow() {
			return false
		}
		if !second.Allow() {
			first.Refund()
			return false
		}
		return true
	}
}
