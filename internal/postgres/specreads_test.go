package postgres_test

import (
	"context"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
	"shop-assist/internal/testdb"
)

func TestConcurrentSpecReadsMergeAndLiveIdentityRefreshes(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	const id = 241
	rows := []specread.Cached{
		{ProductID: id, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5"}, FieldSources: map[string]string{"socket": "parsed"}},
		{ProductID: id, Category: builder.CPU, Specs: builder.Specs{PowerWatts: 88}, AIFields: []string{"powerWatts"},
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
	if err := db.RefreshKnownProducts(ctx, []pricing.Product{{ID: id, Title: "AMD Ryzen", PriceTomans: &amount}}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.CachedSpecRead(ctx, id, builder.CPU)
	if err != nil || !ok || got.Title != "AMD Ryzen" || got.Specs.Socket != "AM5" || got.Specs.PowerWatts != 88 ||
		got.FieldSources["socket"] != "parsed" || got.FieldSources["powerWatts"] != "web" || got.SourceURL == "" {
		t.Fatalf("cached row = %+v, %t, %v", got, ok, err)
	}
}

func TestCatalogListsBothTitles(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	amount := int64(10_500_000)
	product := pricing.Product{ID: 242, Title: "پردازنده ای ام دی مدل Ryzen 5 7600", TitleEn: "AMD Ryzen 5 7600 Processor", PriceTomans: &amount, InStock: true}
	if err := db.ObserveProducts(ctx, builder.CPU, "AMD", []pricing.Product{product}); err != nil {
		t.Fatal(err)
	}
	parts, err := db.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if part.ID == "dk-242" {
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
