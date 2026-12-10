package postgres_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/postgres"
	"shop-assist/internal/testdb"
)

func yes() *bool { v := true; return &v }
func no() *bool  { v := false; return &v }

func learnedCPU(id int64) catalog.Part {
	return catalog.Part{ID: fmt.Sprintf("dk-%d", id), Category: builder.CPU, Manufacturer: "AMD", Model: "Ryzen X",
		SourceURL: "https://www.amd.com/x", Origin: catalog.OriginLearned, DigikalaProductID: id,
		Specs: builder.Specs{Socket: "AM5", PowerWatts: 65, IntegratedGraphics: yes()}}
}

func catalogPart(t *testing.T, db *postgres.Store, id string) catalog.Part {
	t.Helper()
	parts, err := db.Catalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if part.ID == id {
			return part
		}
	}
	t.Fatalf("part %s missing", id)
	return catalog.Part{}
}

func TestMatchCatalogPart(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenWithLegacyParts(t)
	parts := testdb.LegacyParts(t, db)
	cpus := firstParts(parts, builder.CPU, 2)
	a, b := cpus[0].ID, cpus[1].ID
	if ok, err := db.MatchCatalogPart(ctx, a, 501); err != nil || !ok {
		t.Fatalf("first match = %v, %v", ok, err)
	}
	if ok, err := db.MatchCatalogPart(ctx, a, 502); err != nil || ok {
		t.Fatalf("rematch = %v, %v", ok, err)
	}
	legacy, err := db.LegacyCatalogParts(ctx, []string{a})
	if err != nil || len(legacy) != 1 || legacy[0].DigikalaProductID != 501 || legacy[0].Origin != catalog.OriginRetired {
		t.Fatalf("part = %+v, %v", legacy, err)
	}
	if ok, err := db.MatchCatalogPart(ctx, b, 501); err != nil || ok {
		t.Fatalf("taken product = %v, %v", ok, err)
	}
	if ok, err := db.ClearCatalogMatch(ctx, a); err != nil || !ok {
		t.Fatalf("clear = %v, %v", ok, err)
	}
	legacy, err = db.LegacyCatalogParts(ctx, []string{a})
	if err != nil || len(legacy) != 1 || legacy[0].DigikalaProductID != 0 {
		t.Fatalf("still matched: %+v, %v", legacy, err)
	}
	if ok, _ := db.ClearCatalogMatch(ctx, a); ok {
		t.Fatal("clearing twice reported true")
	}
}

func TestLearnPartAndList(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if ok, err := db.LearnPart(ctx, learnedCPU(777), at); err != nil || !ok {
		t.Fatalf("learn = %v, %v", ok, err)
	}
	if ok, err := db.LearnPart(ctx, learnedCPU(777), at); err != nil || !ok {
		t.Fatalf("relearn = %v, %v", ok, err)
	}
	check := func() {
		t.Helper()
		got := catalogPart(t, db, "dk-777")
		if got.Origin != catalog.OriginLearned || got.LearnedAt == nil || !got.LearnedAt.Equal(at) ||
			got.DigikalaProductID != 777 || got.Specs.IntegratedGraphics == nil || !*got.Specs.IntegratedGraphics {
			t.Fatalf("part = %+v", got)
		}
		learned, err := db.LearnedParts(ctx)
		if err != nil || len(learned) != 1 || learned[0].ID != "dk-777" {
			t.Fatalf("learned = %+v, %v", learned, err)
		}
	}
	check()
	check()
}

func TestLearnPartUpdatesLearnedRow(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	first := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	if ok, err := db.LearnPart(ctx, learnedCPU(790), first); err != nil || !ok {
		t.Fatalf("learn = %v, %v", ok, err)
	}
	again := learnedCPU(790)
	again.Model, again.Manufacturer = "Ryzen 5 7600", "AMD Inc"
	again.Specs = builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: no()}
	later := first.Add(48 * time.Hour)
	if ok, err := db.LearnPart(ctx, again, later); err != nil || !ok {
		t.Fatalf("relearn = %v, %v", ok, err)
	}
	rows, err := db.LearnedParts(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("learned rows: %+v, %v", rows, err)
	}
	got := rows[0]
	if got.Model != "Ryzen 5 7600" || got.Manufacturer != "AMD Inc" || got.Specs.PowerWatts != 88 ||
		got.Specs.IntegratedGraphics == nil || *got.Specs.IntegratedGraphics || got.LearnedAt == nil || !got.LearnedAt.Equal(later) {
		t.Fatalf("part = %+v", got)
	}
}

func TestLearnPartKeepsRetiredRecordsAndUpdatesStoredSpecs(t *testing.T) {
	ctx := context.Background()
	db := testdb.OpenWithLegacyParts(t)
	seed := firstParts(testdb.LegacyParts(t, db), builder.CPU, 1)[0]
	if ok, err := db.MatchCatalogPart(ctx, seed.ID, 791); err != nil || !ok {
		t.Fatalf("match = %v, %v", ok, err)
	}
	// A retired row keeps its legacy product association while verification updates the new store.
	if ok, err := db.LearnPart(ctx, learnedCPU(791), time.Now()); err != nil || ok {
		t.Fatalf("learn over seed = %v, %v", ok, err)
	}
	retired, err := db.LegacyCatalogParts(ctx, []string{seed.ID})
	if err != nil || len(retired) != 1 || retired[0].Origin != catalog.OriginRetired || retired[0].Model != seed.Model || retired[0].LearnedAt != nil {
		t.Fatalf("retired row changed: %+v, %v", retired, err)
	}
	if got := catalogPart(t, db, "dk-791"); got.Specs.Socket != "AM5" {
		t.Fatalf("verified specs missing from stored catalog: %+v", got)
	}
	if learned, err := db.LearnedParts(ctx); err != nil || len(learned) != 0 {
		t.Fatalf("learned = %+v, %v", learned, err)
	}
}

func TestLearnPartRejectsInvalid(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	badID := learnedCPU(778)
	badID.ID = "dk-1"
	ftp := learnedCPU(779)
	ftp.SourceURL = "ftp://www.amd.com/x"
	relative := learnedCPU(782)
	relative.SourceURL = "/amd/x"
	specs := learnedCPU(780)
	specs.Specs = builder.Specs{Wattage: 500}
	origin := learnedCPU(781)
	origin.Origin = catalog.OriginSeed
	for _, part := range []catalog.Part{badID, ftp, relative, specs, origin} {
		if ok, err := db.LearnPart(ctx, part, time.Now()); err == nil || ok {
			t.Fatalf("%s accepted: %v, %v", part.ID, ok, err)
		}
	}
	if learned, err := db.LearnedParts(ctx); err != nil || len(learned) != 0 {
		t.Fatalf("learned = %+v, %v", learned, err)
	}
}

func TestRemoveLearnedPart(t *testing.T) {
	ctx := context.Background()
	db, owner, parts := openWithOwner(t)
	seedID := firstParts(parts, builder.CPU, 1)[0].ID
	if err := db.RemoveLearnedPart(ctx, seedID); !errors.Is(err, postgres.ErrNotLearned) {
		t.Fatalf("seed removal = %v", err)
	}
	if err := db.RemoveLearnedPart(ctx, "dk-nothing"); !errors.Is(err, postgres.ErrNotLearned) {
		t.Fatalf("missing removal = %v", err)
	}
	for _, id := range []int64{801, 802} {
		if ok, err := db.LearnPart(ctx, learnedCPU(id), time.Now()); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	price := int64(1)
	if _, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Uses it", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.CPU, CatalogID: "dk-801", PriceTomans: &price}, PriceEdited: true},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := db.RemoveLearnedPart(ctx, "dk-801"); !errors.Is(err, postgres.ErrPartInUse) {
		t.Fatalf("in-use removal = %v", err)
	}
	if err := db.RemoveLearnedPart(ctx, "dk-802"); err != nil {
		t.Fatal(err)
	}
	learned, _ := db.LearnedParts(ctx)
	if len(learned) != 1 || learned[0].ID != "dk-801" {
		t.Fatalf("learned = %+v", learned)
	}
}
