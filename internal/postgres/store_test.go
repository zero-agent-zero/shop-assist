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
	"shop-assist/internal/shop"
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

func TestSaveBuildKeepsOfferSnapshot(t *testing.T) {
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
	quote := &builder.Offer{Shop: "digikala", ListingID: "7", Title: "Ryzen", URL: "https://www.digikala.com/product/dkp-7/", Image: "https://img/7.jpg",
		PriceTomans: &price, FetchedAt: fetched, InStock: true, CheckedAt: checked}
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Mixed", Selections: []builder.SelectionInput{
		{Selection: builder.Selection{Category: builder.Case, CatalogID: cases[0].ID, PriceTomans: &casePrice}, PriceEdited: true},
		{Selection: builder.Selection{Category: builder.CPU, CatalogID: cpus[0].ID, PriceTomans: &price, PriceUpdatedAt: &fetched,
			Offer: quote, OfferToken: "never-stored"}},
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
		if cpu.CatalogName != cpus[0].Model || cpu.Offer == nil || cpu.Offer.ListingID != "7" ||
			cpu.PriceTomans == nil || *cpu.PriceTomans != 9_800_000 || cpu.PriceUpdatedAt == nil || !cpu.PriceUpdatedAt.Equal(fetched) {
			t.Fatalf("cpu: %+v", cpu)
		}
		if !cpu.Offer.FetchedAt.Equal(fetched) || !cpu.Offer.CheckedAt.Equal(checked) || !cpu.Offer.InStock || cpu.Offer.Image != quote.Image || cpu.Offer.Title != "Ryzen" {
			t.Fatalf("quote: %+v", cpu.Offer)
		}
		if cpu.OfferToken != "" {
			t.Fatal("token was persisted")
		}
		if box.Offer != nil {
			t.Fatalf("case: %+v", box)
		}
		if got := build.Prices; got.ManualTomans != 4_200_000 || got.ManualCount != 1 || got.Shops["digikala"].Tomans != 9_800_000 ||
			got.Shops["digikala"].Count != 1 || got.Shops["digikala"].OldestAt == nil || !got.Shops["digikala"].OldestAt.Equal(fetched) {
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
	if got := list[0].Prices; got.ManualTomans != 4_200_000 || got.ManualCount != 1 || got.Shops["digikala"].Tomans != 9_800_000 ||
		got.Shops["digikala"].Count != 1 || got.Shops["digikala"].OldestAt == nil || !got.Shops["digikala"].OldestAt.Equal(fetched) {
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
	if cpu.Offer != nil || cpu.PriceTomans != nil {
		t.Fatalf("switched cpu: %+v", cpu)
	}
}

func TestSelectionsWithoutOfferAreManual(t *testing.T) {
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
	if got.Offer != nil || got.PriceTomans == nil || *got.PriceTomans != price {
		t.Fatalf("selection: %+v", got)
	}
	if saved.Prices.ManualCount != 1 || len(saved.Prices.Shops) != 0 {
		t.Fatalf("prices: %+v", saved.Prices)
	}
}

var _ specread.Store = (*postgres.Store)(nil)

func TestSpecReadCacheRoundTrip(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	ref := shop.Ref{Shop: "digikala", ID: "12345678"}
	if _, ok, err := db.CachedSpecRead(ctx, ref, builder.CPU); err != nil || ok {
		t.Fatalf("empty: ok=%v err=%v", ok, err)
	}
	read := specread.Cached{Ref: ref, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88},
		FieldSources: map[string]string{"socket": "table", "powerWatts": "table"},
		AIFields:     []string{"socket", "powerWatts"}, MatchesCategory: true, Model: "m", ParserVersion: 1,
		ReadAt: time.Date(2026, 12, 1, 8, 30, 0, 0, time.UTC)}
	if err := db.SaveSpecRead(ctx, read); err != nil {
		t.Fatal(err)
	}
	got, ok, err := db.CachedSpecRead(ctx, ref, builder.CPU)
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
	got, _, _ = db.CachedSpecRead(ctx, ref, builder.CPU)
	if got.Model != "m2" || got.MatchesCategory || got.Specs.Socket != "" || len(got.AIFields) != 0 {
		t.Fatalf("not replaced: %+v", got)
	}
	other := read
	other.Category = builder.Graphics
	if err := db.SaveSpecRead(ctx, other); err != nil {
		t.Fatal(err)
	}
	// A listing is in one part: a read in another category moves it there.
	got, ok, _ = db.CachedSpecRead(ctx, ref, builder.Graphics)
	if !ok || got.Model != "m" || got.Specs.Socket != "AM5" {
		t.Fatalf("moved part: %+v", got)
	}
	if _, ok, _ = db.CachedSpecRead(ctx, ref, builder.CPU); ok {
		t.Fatal("listing still in its old part")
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

func TestMergeListingPartsJoinsOffersUnlessSpecsConflict(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	list := func(shopCode, id, title string) shop.Listing {
		price := int64(1_000_000)
		return shop.Listing{Ref: shop.Ref{Shop: shopCode, ID: id}, Title: title, URL: "https://example.test/" + id, PriceTomans: &price, InStock: true}
	}
	a, b, c := list("digikala", "1", "alpha one"), list("technolife", "1", "beta two"), list("technolife", "2", "gamma three")
	if err := db.ObserveProducts(ctx, builder.Power, "", []shop.Listing{a, b, c}); err != nil {
		t.Fatal(err)
	}
	ids, err := db.PartIDs(ctx, []shop.Ref{a.Ref, b.Ref, c.Ref})
	if err != nil || len(ids) != 3 || ids[a.Ref] == ids[b.Ref] {
		t.Fatalf("ids = %v, %v", ids, err)
	}
	// Different stored wattage: never joined.
	if err := db.ExecForTest(ctx, `UPDATE parts SET specs='{"wattage":650}' WHERE id=$1`, ids[a.Ref]); err != nil {
		t.Fatal(err)
	}
	if err := db.ExecForTest(ctx, `UPDATE parts SET specs='{"wattage":750}' WHERE id=$1`, ids[c.Ref]); err != nil {
		t.Fatal(err)
	}
	if joined, err := db.MergeListingParts(ctx, a.Ref, c.Ref); err != nil || joined {
		t.Fatalf("conflicting specs joined = %v, %v", joined, err)
	}
	// The part that is left also keeps a field only the other part knew.
	if err := db.ExecForTest(ctx, `UPDATE parts SET specs='{"formFactor":"ATX"}', ai_fields='{formFactor}' WHERE id=$1`, ids[b.Ref]); err != nil {
		t.Fatal(err)
	}
	if joined, err := db.MergeListingParts(ctx, a.Ref, b.Ref); err != nil || !joined {
		t.Fatalf("joined = %v, %v", joined, err)
	}
	after, _ := db.PartIDs(ctx, []shop.Ref{a.Ref, b.Ref})
	if after[a.Ref] != after[b.Ref] {
		t.Fatalf("after = %v", after)
	}
	summary, err := db.PartSummaries(ctx, []int64{after[a.Ref]})
	if err != nil || summary[after[a.Ref]].Specs.Wattage != 650 || summary[after[a.Ref]].Specs.FormFactor != "ATX" {
		t.Fatalf("merged specs = %+v, %v", summary, err)
	}
	sellers, err := db.PartShops(ctx, []shop.Ref{a.Ref, c.Ref})
	if err != nil || len(sellers[a.Ref]) != 2 || len(sellers[c.Ref]) != 1 {
		t.Fatalf("part shops = %v, %v", sellers, err)
	}
	offers, err := db.PartOffers(ctx, b.Ref)
	if err != nil || len(offers) != 2 || offers[0].Shop == "" {
		t.Fatalf("offers = %+v, %v", offers, err)
	}
	if joined, _ := db.MergeListingParts(ctx, a.Ref, b.Ref); joined {
		t.Fatal("joined twice")
	}

	pair := postgres.OrderedPair(b.Ref, a.Ref)
	if err := db.SaveListingMatches(ctx, map[postgres.MatchPair]bool{pair: true}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListingMatches(ctx, []postgres.MatchPair{pair, postgres.OrderedPair(a.Ref, c.Ref)})
	if err != nil || len(got) != 1 || !got[pair] {
		t.Fatalf("matches = %v, %v", got, err)
	}
}

func TestColoursAreSeparateParts(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	list := func(shopCode, id, title string) shop.Listing {
		price := int64(6_000_000)
		return shop.Listing{Ref: shop.Ref{Shop: shopCode, ID: id}, Title: title, URL: "https://example.test/" + id, PriceTomans: &price, InStock: true}
	}
	black, white := list("digikala", "71", "NZXT H7 Flow Black"), list("technolife", "72", "NZXT H7 Flow White")
	again := list("technolife", "73", "کیس NZXT H7 Flow مشکی")
	all := []shop.Listing{black, white, again}
	if err := db.ObserveProducts(ctx, builder.Case, "", all); err != nil {
		t.Fatal(err)
	}
	refs := []shop.Ref{black.Ref, white.Ref, again.Ref}
	ids, err := db.PartIDs(ctx, refs)
	if err != nil || ids[black.Ref] == ids[white.Ref] || ids[black.Ref] != ids[again.Ref] {
		t.Fatalf("ids %v, %v", ids, err)
	}
	if joined, err := db.MergeListingParts(ctx, black.Ref, white.Ref); err != nil || joined {
		t.Fatalf("joined %v, %v", joined, err)
	}
	// As joined before colours counted: the other colour is neither offered nor
	// called cheaper, and the next search splits them, specs kept.
	if err := db.ExecForTest(ctx, `UPDATE offers SET part_id=$1, price_tomans=1 WHERE listing_id='72'`, ids[black.Ref]); err != nil {
		t.Fatal(err)
	}
	if err := db.ExecForTest(ctx, `UPDATE parts SET specs='{"formFactor":"ATX"}', parser_version=4 WHERE id=$1`, ids[black.Ref]); err != nil {
		t.Fatal(err)
	}
	offers, err := db.PartOffers(ctx, black.Ref)
	if err != nil || len(offers) != 2 {
		t.Fatalf("offers %+v, %v", offers, err)
	}
	if other, _, ok, err := db.CheapestOther(ctx, ids[black.Ref], black.Ref); err != nil || !ok || other != again.Ref {
		t.Fatalf("cheapest other %v %v %v", other, ok, err)
	}
	if err := db.ObserveProducts(ctx, builder.Case, "", all); err != nil {
		t.Fatal(err)
	}
	ids, err = db.PartIDs(ctx, refs)
	if err != nil || ids[black.Ref] == ids[white.Ref] || ids[black.Ref] != ids[again.Ref] {
		t.Fatalf("after split %v, %v", ids, err)
	}
	summaries, err := db.PartSummaries(ctx, []int64{ids[black.Ref], ids[white.Ref]})
	if err != nil || summaries[ids[black.Ref]].Specs.FormFactor != "ATX" || summaries[ids[white.Ref]].Specs.FormFactor != "ATX" {
		t.Fatalf("summaries %+v, %v", summaries, err)
	}
}
