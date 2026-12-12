package postgres_test

import (
	"context"
	"testing"
	"time"

	"shop-assist/internal/testdb"
)

func TestChoiceGroupsAreStoredAndReplaced(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	if _, _, _, found, err := db.ChoiceGroup(ctx, "ssd"); err != nil || found {
		t.Fatalf("empty table: found=%v err=%v", found, err)
	}
	at := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	if err := db.SaveChoiceGroup(ctx, "ssd", []byte(`{"brands":[{"id":"samsung","name":"Samsung"}]}`), false, at); err != nil {
		t.Fatal(err)
	}
	later := at.Add(12 * time.Hour)
	if err := db.SaveChoiceGroup(ctx, "ssd", []byte(`{"brands":[]}`), true, later); err != nil {
		t.Fatal(err)
	}
	raw, complete, got, found, err := db.ChoiceGroup(ctx, "ssd")
	if err != nil || !found || !complete || !got.Equal(later) || string(raw) != `{"brands": []}` {
		t.Fatalf("got %s complete=%v at=%s found=%v err=%v", raw, complete, got, found, err)
	}
}
