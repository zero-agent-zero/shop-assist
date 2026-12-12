package cache

import (
	"context"
	"testing"
	"time"
)

func TestMemoryExpires(t *testing.T) {
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	m := NewMemory(func() time.Time { return now })
	ctx := context.Background()
	m.Set(ctx, "k", []byte("v"), time.Minute)
	if got, ok := m.Get(ctx, "k"); !ok || string(got) != "v" {
		t.Fatalf("got %q, %v", got, ok)
	}
	now = now.Add(time.Minute)
	if _, ok := m.Get(ctx, "k"); ok {
		t.Fatal("value outlived its TTL")
	}
	m.Set(ctx, "none", []byte("v"), 0)
	if _, ok := m.Get(ctx, "none"); ok {
		t.Fatal("zero TTL stored a value")
	}
}
