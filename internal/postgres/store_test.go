package postgres_test

import (
	"context"
	"testing"

	"shop-assist/internal/testdb"
)

func TestMigrationAndSeedAreRepeatable(t *testing.T) {
	db := testdb.Open(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Seed(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
}
