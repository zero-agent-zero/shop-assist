package postgres_test

import (
	"context"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/shop"
	"shop-assist/internal/testdb"
)

func yes() *bool { v := true; return &v }

func TestLearnPartVerifiesTheListingsPart(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	ref := shop.Ref{Shop: "digikala", ID: "801"}
	learned := catalog.Part{Category: builder.CPU, Manufacturer: "AMD", Model: "Ryzen X", SourceURL: "https://www.amd.com/x", Ref: &ref,
		Specs: builder.Specs{Socket: "AM5", PowerWatts: 65, IntegratedGraphics: yes()}}
	if ok, err := db.LearnPart(ctx, learned, time.Now()); err != nil || ok {
		t.Fatalf("unknown listing learned: %v, %v", ok, err)
	}
	price := int64(1_000)
	if err := db.ObserveProducts(ctx, builder.CPU, "AMD", []shop.Listing{{Ref: ref, Title: "Ryzen X", PriceTomans: &price, InStock: true}}); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.LearnPart(ctx, learned, time.Now()); err != nil || !ok {
		t.Fatalf("learn = %v, %v", ok, err)
	}
	got, ok, err := db.CachedSpecRead(ctx, ref, builder.CPU)
	if err == nil && !ok {
		// ObserveProducts stores no read; a learned part is read-less but verified.
		parts, cerr := db.Catalog(ctx)
		if cerr != nil || len(parts) != 1 || parts[0].Specs.Socket != "AM5" || parts[0].FieldSources["socket"] != "web" ||
			parts[0].Ref == nil || *parts[0].Ref != ref {
			t.Fatalf("catalog = %+v, %v", parts, cerr)
		}
		return
	}
	if err != nil || got.Specs.Socket != "AM5" {
		t.Fatalf("cached = %+v, %v", got, err)
	}
}
