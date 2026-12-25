package postgres_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/testdb"
)

// Searches of the same parts run at once (visitors, the background sweep),
// each with the shops' results in its own order. None may lose its results:
// a listing left without a part shows one shop although two sell it.
func TestObserveKeepsEveryListingWhenSearchesRunAtOnce(t *testing.T) {
	db := testdb.Open(t)
	price := int64(1000)
	var listings []shop.Listing
	var refs []shop.Ref
	for i := range 40 {
		for _, code := range []string{"digikala", "technolife"} {
			ref := shop.Ref{Shop: code, ID: fmt.Sprint(i + 1)}
			refs = append(refs, ref)
			listings = append(listings, shop.Listing{Ref: ref, Title: fmt.Sprintf("پاور گرین مدل GP%dA-GED", 300+i), URL: "https://example.test/p", PriceTomans: &price, InStock: true})
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 8 {
		mine := slices.Clone(listings)
		if i%2 == 1 {
			slices.Reverse(mine)
		}
		wg.Go(func() {
			for range 3 {
				errs <- db.ObserveProducts(ctx, builder.Power, "", mine)
			}
		})
	}
	wg.Wait()
	close(errs)
	failed := 0
	var last error
	for err := range errs {
		if err != nil {
			failed, last = failed+1, err
		}
	}
	if failed > 0 {
		t.Errorf("%d of 24 searches lost their results, last: %v", failed, last)
	}
	ids, err := db.PartIDs(ctx, refs)
	if err != nil || len(ids) != len(refs) {
		t.Fatalf("stored %d of %d listings: %v", len(ids), len(refs), err)
	}
	for i := 0; i < len(refs); i += 2 {
		if ids[refs[i]] != ids[refs[i+1]] {
			t.Errorf("%v and %v are the same product but sit in two parts", refs[i], refs[i+1])
		}
	}
}
