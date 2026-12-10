package testdb

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/catalog"
	"shop-assist/internal/postgres"
)

//go:embed testdata/legacy_catalog.json
var legacyCatalog []byte

func Open(t *testing.T) *postgres.Store {
	t.Helper()
	return open(t, false)
}

// OpenWithLegacyParts installs the old catalog as retired records, as found
// in a database upgraded from before the live Digikala catalog.
func OpenWithLegacyParts(t *testing.T) *postgres.Store {
	t.Helper()
	return open(t, true)
}

func legacyParts(t *testing.T) []catalog.Part {
	t.Helper()
	var parts []catalog.Part
	if err := json.Unmarshal(legacyCatalog, &parts); err != nil {
		t.Fatal(err)
	}
	return parts
}

func LegacyParts(t *testing.T, db *postgres.Store) []catalog.Part {
	t.Helper()
	var ids []string
	for _, part := range legacyParts(t) {
		ids = append(ids, part.ID)
	}
	parts, err := db.LegacyCatalogParts(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	return parts
}

func open(t *testing.T, legacy bool) *postgres.Store {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, raw)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	var random [8]byte
	rand.Read(random[:])
	schema := "shop_test_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	address, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	query.Set("search_path", schema)
	address.RawQuery = query.Encode()
	db, err := postgres.Open(ctx, address.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if legacy {
		table := pgx.Identifier{schema, "catalog_parts"}.Sanitize()
		for _, part := range legacyParts(t) {
			if _, err := admin.Exec(ctx, "INSERT INTO "+table+
				" (id,category,manufacturer,model,source_url,specs,origin) VALUES ($1,$2,$3,$4,$5,$6,'retired')",
				part.ID, part.Category, part.Manufacturer, part.Model, part.SourceURL, part.Specs); err != nil {
				t.Fatalf("legacy catalog fixture: %v", err)
			}
		}
	}
	return db
}
