package interview

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// uncheckedAll is an AI check that could not run.
type uncheckedAll struct{}

func (uncheckedAll) Filter(_ context.Context, _ builder.Category, l []shop.Listing) ([]shop.Listing, []shop.Listing) {
	return nil, l
}

type storedGroup struct {
	raw      []byte
	complete bool
	at       time.Time
}

// memChoices is the choice_groups table.
type memChoices struct {
	mu     sync.Mutex
	groups map[string]storedGroup
	saves  int
}

func (m *memChoices) ChoiceGroup(_ context.Context, name string) ([]byte, bool, time.Time, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	g, ok := m.groups[name]
	return g.raw, g.complete, g.at, ok, nil
}

func (m *memChoices) SaveChoiceGroup(_ context.Context, name string, raw []byte, complete bool, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.groups == nil {
		m.groups = map[string]storedGroup{}
	}
	m.groups[name] = storedGroup{raw, complete, at}
	m.saves++
	return nil
}

func TestChoicesAreStoredAndServedUntilTheBackgroundRefreshes(t *testing.T) {
	r, _ := sizedRig(t)
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	s := r.suggester()
	store := &memChoices{}
	s.o.Choices = store
	s.o.Now = func() time.Time { return now }

	ask := func() Choices {
		t.Helper()
		got, err := s.Choices(context.Background(), "gaming", "1440p")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := ask()
	searches := len(r.prices.queries)
	if len(store.groups) != len(brandGroups) {
		t.Fatalf("stored %d groups, want %d", len(store.groups), len(brandGroups))
	}
	// Served from the store however old; requests never read the shops again.
	now = now.Add(48 * time.Hour)
	if second := ask(); !reflect.DeepEqual(first, second) || len(r.prices.queries) != searches {
		t.Fatalf("stored answer: %d searches, %+v", len(r.prices.queries)-searches, second)
	}

	tried := map[string]time.Time{}
	now = time.Date(2026, 12, 11, 11, 0, 0, 0, time.UTC) // 11 h after the first read
	s.refreshChoices(context.Background(), tried)
	if len(r.prices.queries) != searches {
		t.Fatal("refreshed before 12 hours")
	}
	now = now.Add(time.Hour)
	s.refreshChoices(context.Background(), tried)
	if len(r.prices.queries) != 2*searches {
		t.Fatalf("after 12 hours: %d searches, want %d", len(r.prices.queries), 2*searches)
	}
	for name, g := range store.groups {
		if !g.at.Equal(now) {
			t.Fatalf("%s stored at %s, want %s", name, g.at, now)
		}
	}
}

func TestIncompleteChoicesNeverReplaceCompleteOnes(t *testing.T) {
	r, _ := sizedRig(t)
	now := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	s := r.suggester()
	store := &memChoices{}
	s.o.Choices = store
	s.o.Now = func() time.Time { return now }
	if _, err := s.Choices(context.Background(), "gaming", "1440p"); err != nil {
		t.Fatal(err)
	}
	before := store.groups["ssd"]
	if !before.complete || len(before.raw) == 0 {
		t.Fatalf("first read %+v", before)
	}

	// The AI check fails during the refresh: the stored brands stay.
	s.o.Check = uncheckedAll{}
	now = now.Add(13 * time.Hour)
	tried := map[string]time.Time{}
	s.refreshChoices(context.Background(), tried)
	if after := store.groups["ssd"]; !reflect.DeepEqual(after, before) {
		t.Fatalf("incomplete read replaced the stored one: %+v", after)
	}
	// Tried again only after partialRetry.
	searches := len(r.prices.queries)
	now = now.Add(partialRetry - time.Minute)
	s.refreshChoices(context.Background(), tried)
	if len(r.prices.queries) != searches {
		t.Fatal("retried too soon")
	}
	now = now.Add(time.Minute)
	s.refreshChoices(context.Background(), tried)
	if len(r.prices.queries) == searches {
		t.Fatal("not retried after partialRetry")
	}
}

func TestChoicesKeepBrandsWhenCheckFails(t *testing.T) {
	r, _ := sizedRig(t)
	s := r.suggester()
	s.o.Check = uncheckedAll{}
	store := &memChoices{}
	s.o.Choices = store
	got, err := s.Choices(context.Background(), "gaming", "1440p")
	if err != nil || len(got.Groups["ssd"].Brands) == 0 {
		t.Fatalf("no brands: %+v, %v", got.Groups["ssd"], err)
	}
	// Stored as incomplete, so the background reads it again soon.
	if store.groups["ssd"].complete {
		t.Fatal("unchecked read stored as complete")
	}
}
