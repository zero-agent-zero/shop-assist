package httpapp

import (
	"sync"
	"time"
)

// limiter allows up to limit calls per key in fixed windows. It keeps one
// small entry per active key and drops expired ones at most once per window.
type limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	now     func() time.Time
	pruned  time.Time
	windows map[string]fixedWindow
}

type fixedWindow struct {
	start time.Time
	count int
}

func newLimiter(limit int, window time.Duration) *limiter {
	return &limiter{limit: limit, window: window, now: time.Now, windows: map[string]fixedWindow{}}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.pruned) >= l.window {
		for k, w := range l.windows {
			if now.Sub(w.start) >= l.window {
				delete(l.windows, k)
			}
		}
		l.pruned = now
	}
	w, ok := l.windows[key]
	if !ok || now.Sub(w.start) >= l.window {
		w = fixedWindow{start: now}
	}
	if w.count >= l.limit {
		return false
	}
	w.count++
	l.windows[key] = w
	return true
}

// refund takes back one call allowed for key in its current window.
func (l *limiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.windows[key]; ok && w.count > 0 && l.now().Sub(w.start) < l.window {
		w.count--
		l.windows[key] = w
	}
}
