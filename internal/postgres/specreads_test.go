package postgres_test

import (
	"context"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
	"shop-assist/internal/testdb"
)

func TestConcurrentSpecReadsMergeAndLiveIdentityRefreshes(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	ref := shop.Ref{Shop: "digikala", ID: "241"}
	rows := []specread.Cached{
		{Ref: ref, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5"}, FieldSources: map[string]string{"socket": "parsed"}},
		{Ref: ref, Category: builder.CPU, Specs: builder.Specs{PowerWatts: 88}, AIFields: []string{"powerWatts"},
			FieldSources: map[string]string{"powerWatts": "web"}, SourceURL: "https://www.amd.com/example"},
	}
	errs := make(chan error, len(rows))
	for _, row := range rows {
		row.MatchesCategory, row.ParserVersion, row.ReadAt = true, specread.ParserVersion, time.Now()
		go func() { errs <- db.SaveSpecRead(ctx, row) }()
	}
	for range rows {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	amount := int64(900)
	if err := db.RefreshKnownProducts(ctx, []shop.Listing{{Ref: ref, Title: "AMD Ryzen", PriceTomans: &amount}}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.CachedSpecRead(ctx, ref, builder.CPU)
	if err != nil || !ok || got.Title != "AMD Ryzen" || got.Specs.Socket != "AM5" || got.Specs.PowerWatts != 88 ||
		got.FieldSources["socket"] != "parsed" || got.FieldSources["powerWatts"] != "web" || got.SourceURL == "" {
		t.Fatalf("cached row = %+v, %t, %v", got, ok, err)
	}
}

func TestCatalogListsBothTitles(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	amount := int64(10_500_000)
	product := shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: "242"}, Title: "پردازنده ای ام دی مدل Ryzen 5 7600", TitleEn: "AMD Ryzen 5 7600 Processor", PriceTomans: &amount, InStock: true}
	if err := db.ObserveProducts(ctx, builder.CPU, "AMD", []shop.Listing{product}); err != nil {
		t.Fatal(err)
	}
	parts, err := db.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if part.Ref != nil && *part.Ref == product.Ref {
			if part.Model != product.Title || part.ModelEn != product.TitleEn {
				t.Fatalf("titles = %q / %q", part.Model, part.ModelEn)
			}
			return
		}
	}
	t.Fatalf("observed part not listed: %+v", parts)
}

func TestChipPowerIsStoredAndUpdated(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	if _, _, ok, err := db.ChipPower(ctx, "rtx 3050 8gb"); ok || err != nil {
		t.Fatalf("empty table: ok=%v err=%v", ok, err)
	}
	const source = "https://www.nvidia.com/en-us/geforce/graphics-cards/30-series/rtx-3050/"
	for _, watts := range []int{115, 130} {
		if err := db.SaveChipPower(ctx, "rtx 3050 8gb", watts, source); err != nil {
			t.Fatal(err)
		}
	}
	watts, got, ok, err := db.ChipPower(ctx, "rtx 3050 8gb")
	if err != nil || !ok || watts != 130 || got != source {
		t.Fatalf("watts %d source %q ok %v err %v", watts, got, ok, err)
	}
	if err := db.SaveChipPower(ctx, "rx 580 8gb", 185, "http://amd.com/x"); err == nil {
		t.Fatal("stored a non-https source")
	}
}

func TestWebMissAndTableReadAreKeptAcrossSaves(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	missAt := time.Date(2026, 12, 11, 1, 0, 0, 0, time.UTC)
	read := specread.Cached{Ref: shop.Ref{Shop: "digikala", ID: "9"}, Category: builder.Power, Title: "Data Plus PSU", Specs: builder.Specs{Wattage: 500},
		FieldSources: map[string]string{"wattage": "table"}, MatchesCategory: true, Model: "m", ParserVersion: specread.ParserVersion,
		ReadAt: missAt, WebMissAt: &missAt, WebMissKey: "sites-a", TableReadAt: &missAt}
	if err := db.SaveSpecRead(ctx, read); err != nil {
		t.Fatal(err)
	}
	// A later table parse knows nothing of either: both stay.
	later := read
	later.Model, later.ReadAt, later.WebMissAt, later.WebMissKey, later.TableReadAt = "go", missAt.Add(time.Hour), nil, "", nil
	if err := db.SaveSpecRead(ctx, later); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.CachedSpecRead(ctx, read.Ref, builder.Power)
	if err != nil || !ok || got.WebMissAt == nil || !got.WebMissAt.Equal(missAt) || got.WebMissKey != "sites-a" ||
		got.TableReadAt == nil || !got.TableReadAt.Equal(missAt) {
		t.Fatalf("%+v ok=%v err=%v", got, ok, err)
	}
	// A newer miss, on a new site list, replaces the old one.
	newer := missAt.Add(48 * time.Hour)
	later.WebMissAt, later.WebMissKey = &newer, "sites-b"
	if err := db.SaveSpecRead(ctx, later); err != nil {
		t.Fatal(err)
	}
	got, _, _ = db.CachedSpecRead(ctx, read.Ref, builder.Power)
	if got.WebMissAt == nil || !got.WebMissAt.Equal(newer) || got.WebMissKey != "sites-b" {
		t.Fatalf("newer miss: %+v", got)
	}
}

func TestPartsToReadAreClaimedThenAskedOnce(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	ref := shop.Ref{Shop: "digikala", ID: "81"}
	if err := db.ObserveProducts(ctx, builder.Power, "", []shop.Listing{{Ref: ref, Title: "Corsair CX650"}}); err != nil {
		t.Fatal(err)
	}
	const week = 7 * 24 * time.Hour
	next := func(every, lease time.Duration) []specread.StoredPart {
		t.Helper()
		parts, err := db.PartsToRead(ctx, every, lease, 10)
		if err != nil {
			t.Fatal(err)
		}
		return parts
	}
	got := next(week, 0)
	if len(got) != 1 || got[0].MakerAsked || len(got[0].Refs) != 1 || got[0].Refs[0] != ref {
		t.Fatalf("first: %+v", got)
	}
	// Not reported read: handed out again once the lease is over.
	if got := next(week, time.Hour); len(got) != 1 {
		t.Fatalf("after the lease: %+v", got)
	}
	if got := next(week, time.Hour); len(got) != 0 {
		t.Fatalf("during the lease: %+v", got)
	}
	if err := db.PartRead(ctx, got[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if got := next(week, time.Hour); len(got) != 0 {
		t.Fatalf("after the read: %+v", got)
	}
	if got := next(0, 0); len(got) != 1 || !got[0].MakerAsked {
		t.Fatalf("later: %+v", got)
	}
}
