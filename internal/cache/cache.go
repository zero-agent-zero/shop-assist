// Package cache keeps byte values for a limited time. Callers depend on the
// Cache interface, so the in-memory store can be swapped for a shared one
// (Redis) without changing them.
package cache

import (
	"context"
	"slices"
	"sync"
	"time"
)

// Cache stores values by key until their TTL passes. A store that cannot be
// reached answers as a miss and drops writes.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration)
}

const maxItems = 500

// Memory is a Cache held in this process.
type Memory struct {
	mu    sync.Mutex
	items map[string]item
	now   func() time.Time
}

type item struct {
	value   []byte
	expires time.Time
}

// NewMemory builds an empty Memory; now may be nil.
func NewMemory(now func() time.Time) *Memory {
	if now == nil {
		now = time.Now
	}
	return &Memory{items: map[string]item{}, now: now}
}

// Get returns a copy of the value stored under key, if it has not expired.
func (m *Memory) Get(_ context.Context, key string) ([]byte, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	if !ok || !m.now().Before(it.expires) {
		delete(m.items, key)
		return nil, false
	}
	return slices.Clone(it.value), true
}

// Set stores a copy of value for ttl; a ttl of zero or less stores nothing.
func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) {
	if ttl <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	if len(m.items) >= maxItems {
		for k, it := range m.items {
			if !now.Before(it.expires) {
				delete(m.items, k)
			}
		}
		if len(m.items) >= maxItems {
			m.items = map[string]item{}
		}
	}
	m.items[key] = item{value: slices.Clone(value), expires: now.Add(ttl)}
}
