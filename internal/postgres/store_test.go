package postgres_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"shop-assist/internal/auth"
	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/postgres"
	"shop-assist/internal/specread"
	"shop-assist/internal/testdb"
)

func TestFreshDatabaseHasNoSeedCatalog(t *testing.T) {
	db := testdb.Open(t)
	parts, err := db.Catalog(context.Background())
	if err != nil || len(parts) != 0 {
		t.Fatalf("fresh catalog = %+v, %v", parts, err)
	}
}

func TestMigrationIsRepeatable(t *testing.T) {
	db := testdb.Open(t)
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := db.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func openWithOwner(t *testing.T) (*postgres.Store, int64, []catalog.Part) {
	t.Helper()
	ctx := context.Background()
	db := testdb.OpenWithLegacyParts(t)
	now := time.Now().UTC()
	challenge := auth.Challenge{Phone: "+989120000000", Digest: []byte("code"), CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := db.SaveChallenge(ctx, challenge, "test"); err != nil {
		t.Fatal(err)
	}
	if err := db.ConsumeChallenge(ctx, challenge.Phone, "test", challenge.Digest, []byte("session"), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	account, err := db.SessionAccount(ctx, []byte("session"), now)
	if err != nil {
		t.Fatal(err)
	}
	return db, account.ID, testdb.LegacyParts(t, db)
}

func firstParts(parts []catalog.Part, category builder.Category, n int) []catalog.Part {
	var found []catalog.Part
	for _, part := range parts {
		if part.Category == category && len(found) < n {
			found = append(found, part)
		}
	}
	return found
}

func TestSaveBuildKeepsDigikalaSnapshot(t *testing.T) {
	ctx := context.Background()
	db, owner, parts := openWithOwner(t)
	cpus := firstParts(parts, builder.CPU, 2)
	cases := firstParts(parts, builder.Case, 1)
	if len(cpus) < 2 || len(cases) < 1 {
		t.Fatal("seed catalog lacks parts")
	}
	fetched := time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)
	checked := fetched.Add(2 * time.Hour)
	price, casePrice := int64(9_800_000), int64(4_200_000)
	quote := &builder.DigikalaQuote{ProductID: 7, Title: "Ryzen", URL: "https://www.digikala.com/product/dkp-7/", Image: "https://img/7.jpg",
		PriceTomans: &price, FetchedAt: fetched, InStock: true, CheckedAt: checked}
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Mixed", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.Case, CatalogID: cases[0].ID, PriceTomans: &casePrice}, PriceEdited: true},
		{Selection: builder.Selection{Category: builder.CPU, CatalogID: cpus[0].ID, PriceTomans: &price, PriceUpdatedAt: &fetched,
			PriceSource: builder.PriceDigikala, Digikala: quote, DigikalaToken: "never-stored"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(build builder.Build) {
		t.Helper()
		byCategory := map[builder.Category]builder.Selection{}
		for _, selection := range build.Selections {
			byCategory[selection.Category] = selection
		}
		cpu, box := byCategory[builder.CPU], byCategory[builder.Case]
		if cpu.CatalogName != cpus[0].Manufacturer+" "+cpus[0].Model || cpu.PriceSource != builder.PriceDigikala || cpu.Digikala == nil || cpu.Digikala.ProductID != 7 ||
			cpu.PriceTomans == nil || *cpu.PriceTomans != 9_800_000 || cpu.PriceUpdatedAt == nil || !cpu.PriceUpdatedAt.Equal(fetched) {
			t.Fatalf("cpu: %+v", cpu)
		}
		if !cpu.Digikala.FetchedAt.Equal(fetched) || !cpu.Digikala.CheckedAt.Equal(checked) || !cpu.Digikala.InStock || cpu.Digikala.Image != quote.Image || cpu.Digikala.Title != "Ryzen" {
			t.Fatalf("quote: %+v", cpu.Digikala)
		}
		if cpu.DigikalaToken != "" {
			t.Fatal("token was persisted")
		}
		if box.PriceSource != builder.PriceManual || box.Digikala != nil {
			t.Fatalf("case: %+v", box)
		}
		want := builder.PriceBreakdown{ManualTomans: 4_200_000, ManualCount: 1, DigikalaTomans: 9_800_000, DigikalaCount: 1, OldestDigikalaAt: &fetched}
		if got := build.Prices; got.ManualTomans != want.ManualTomans || got.ManualCount != 1 || got.DigikalaTomans != want.DigikalaTomans ||
			got.DigikalaCount != 1 || got.OldestDigikalaAt == nil || !got.OldestDigikalaAt.Equal(fetched) {
			t.Fatalf("build prices: %+v", got)
		}
	}
	check(saved)
	loaded, err := db.GetBuild(ctx, owner, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	check(loaded)
	token, err := db.ShareBuild(ctx, owner, saved.ID)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := db.SharedBuild(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	check(shared)
	list, err := db.ListBuilds(ctx, owner)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v, %v", list, err)
	}
	if got := list[0].Prices; got.ManualTomans != 4_200_000 || got.ManualCount != 1 || got.DigikalaTomans != 9_800_000 ||
		got.DigikalaCount != 1 || got.OldestDigikalaAt == nil || !got.OldestDigikalaAt.Equal(fetched) {
		t.Fatalf("list prices: %+v", got)
	}

	resaved, err := db.SaveBuild(ctx, owner, saved.ID, builder.BuildInput{Name: "Mixed", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.CPU, CatalogID: cpus[1].ID}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resaved.Selections) != 1 {
		t.Fatalf("selections: %+v", resaved.Selections)
	}
	cpu := resaved.Selections[0]
	if cpu.PriceSource != builder.PriceManual || cpu.Digikala != nil || cpu.PriceTomans != nil {
		t.Fatalf("switched cpu: %+v", cpu)
	}
}

func TestExistingSelectionsMigrateToManual(t *testing.T) {
	ctx := context.Background()
	db, owner, parts := openWithOwner(t)
	cpu := firstParts(parts, builder.CPU, 1)[0]
	price := int64(5_000_000)
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Plain", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.CPU, CatalogID: cpu.ID, PriceTomans: &price}, PriceEdited: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := saved.Selections[0]
	if got.PriceSource != builder.PriceManual || got.Digikala != nil || got.PriceTomans == nil || *got.PriceTomans != price {
		t.Fatalf("selection: %+v", got)
	}
	if saved.Prices.ManualCount != 1 || saved.Prices.DigikalaCount != 0 || saved.Prices.OldestDigikalaAt != nil {
		t.Fatalf("prices: %+v", saved.Prices)
	}
}

var _ specread.Store = (*postgres.Store)(nil)

func TestSpecReadCacheRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	if _, ok, err := db.CachedSpecRead(ctx, 12345678, builder.CPU); err != nil || ok {
		t.Fatalf("empty: ok=%v err=%v", ok, err)
	}
	read := specread.Cached{ProductID: 12345678, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88},
		FieldSources: map[string]string{"socket": "table", "powerWatts": "table"},
		AIFields:     []string{"socket", "powerWatts"}, MatchesCategory: true, Model: "m", ParserVersion: 1,
		ReadAt: time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)}
	if err := db.SaveSpecRead(ctx, read); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.CachedSpecRead(ctx, 12345678, builder.CPU)
	if err != nil || !ok {
		t.Fatalf("read: ok=%v err=%v", ok, err)
	}
	if !got.ReadAt.Equal(read.ReadAt) {
		t.Fatalf("read_at: %v", got.ReadAt)
	}
	got.ReadAt = read.ReadAt
	if !reflect.DeepEqual(got, read) {
		t.Fatalf("got %+v want %+v", got, read)
	}
	replaced := read
	replaced.Specs, replaced.AIFields, replaced.FieldSources, replaced.MatchesCategory, replaced.Model = builder.Specs{}, []string{}, nil, false, "m2"
	if err := db.SaveSpecRead(ctx, replaced); err != nil {
		t.Fatal(err)
	}
	other := read
	other.Category = builder.Graphics
	if err := db.SaveSpecRead(ctx, other); err != nil {
		t.Fatal(err)
	}
	got, _, _ = db.CachedSpecRead(ctx, 12345678, builder.CPU)
	if got.Model != "m2" || got.MatchesCategory || got.Specs.Socket != "" || len(got.AIFields) != 0 {
		t.Fatalf("not replaced: %+v", got)
	}
	got, ok, _ = db.CachedSpecRead(ctx, 12345678, builder.Graphics)
	if !ok || got.Model != "m" || got.Specs.Socket != "AM5" {
		t.Fatalf("separate row: %+v", got)
	}
}

func TestSaveBuildKeepsAIFields(t *testing.T) {
	ctx := context.Background()
	db, owner, parts := openWithOwner(t)
	boxes := firstParts(parts, builder.Case, 1)
	if len(boxes) < 1 {
		t.Fatal("seed catalog lacks parts")
	}
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "AI", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.CPU, CustomName: "Custom", Specs: builder.Specs{Socket: "AM5", PowerWatts: 88}, AIFields: []string{"socket"}}},
		{Selection: builder.Selection{Category: builder.Case, CatalogID: boxes[0].ID, AIFields: []string{"formFactors"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, build := range []builder.Build{saved, mustGet(t, db, owner, saved.ID)} {
		for _, selection := range build.Selections {
			switch selection.Category {
			case builder.CPU:
				if !reflect.DeepEqual(selection.AIFields, []string{"socket"}) {
					t.Fatalf("cpu AIFields: %v", selection.AIFields)
				}
			case builder.Case:
				if selection.AIFields != nil {
					t.Fatalf("catalog AIFields: %v", selection.AIFields)
				}
			}
		}
	}
}

func mustGet(t *testing.T, db *postgres.Store, owner int64, id string) builder.Build {
	t.Helper()
	build, err := db.GetBuild(context.Background(), owner, id)
	if err != nil {
		t.Fatal(err)
	}
	return build
}
