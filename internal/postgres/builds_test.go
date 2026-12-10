package postgres_test

import (
	"context"
	"testing"

	"shop-assist/internal/builder"
)

func manual(category builder.Category, name string, tomans int64, quantity int, edited bool) builder.SelectionInput {
	return builder.SelectionInput{Selection: builder.Selection{Category: category, CustomName: name, PriceTomans: &tomans, Quantity: quantity}, PriceEdited: edited}
}

func storageNames(build builder.Build) []string {
	var names []string
	for _, s := range build.Selections {
		if s.Category == builder.Storage {
			names = append(names, s.CustomName)
		}
	}
	return names
}

func selectionOf(build builder.Build, category builder.Category) builder.Selection {
	for _, s := range build.Selections {
		if s.Category == category {
			return s
		}
	}
	return builder.Selection{}
}

func TestSaveKeepsDrivesInOrderAndMemoryCount(t *testing.T) {
	ctx := context.Background()
	db, owner, _ := openWithOwner(t)
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Drives", Schema: 2, Selections: []builder.SelectionInput{
		manual(builder.Memory, "RAM", 8_000_000, 2, true),
		manual(builder.Storage, "SSD A", 5_000_000, 0, true),
		manual(builder.Storage, "HDD B", 3_000_000, 0, true),
	}})
	if err != nil {
		t.Fatal(err)
	}
	got := mustGet(t, db, owner, saved.ID)
	if names := storageNames(got); len(names) != 2 || names[0] != "SSD A" || names[1] != "HDD B" {
		t.Fatalf("drives %v", names)
	}
	if q := selectionOf(got, builder.Memory).Quantity; q != 2 {
		t.Fatalf("memory quantity %d", q)
	}
	if got.TotalTomans != 24_000_000 || got.PartCount != 2 {
		t.Fatalf("total %d parts %d", got.TotalTomans, got.PartCount)
	}
	list, err := db.ListBuilds(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	s := list[0]
	if s.TotalTomans != 24_000_000 || s.PartCount != 2 || s.MissingPrices != 0 || s.Prices.ManualTomans != 24_000_000 || s.Prices.ManualCount != 3 {
		t.Fatalf("summary %+v", s)
	}
}

func TestOldRowsLoadAsOneDriveCountOne(t *testing.T) {
	ctx := context.Background()
	db, owner, _ := openWithOwner(t)
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Old", Selections: nil})
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"storage", "memory"} {
		if err := db.ExecForTest(ctx, `INSERT INTO build_selections(build_id,category,custom_name,specs,price_source) VALUES($1,$2,'old','{}','manual')`, saved.ID, category); err != nil {
			t.Fatal(err)
		}
	}
	got := mustGet(t, db, owner, saved.ID)
	if len(storageNames(got)) != 1 || selectionOf(got, builder.Memory).Units() != 1 {
		t.Fatalf("selections %+v", got.Selections)
	}
}

func TestManualPriceFollowsDriveIdentity(t *testing.T) {
	ctx := context.Background()
	db, owner, _ := openWithOwner(t)
	first, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Ids", Schema: 2, Selections: []builder.SelectionInput{
		manual(builder.Storage, "A", 5_000_000, 0, true),
		manual(builder.Storage, "B", 3_000_000, 0, true),
	}})
	if err != nil {
		t.Fatal(err)
	}
	stamp := map[string]string{}
	for _, s := range first.Selections {
		stamp[s.CustomName] = s.PriceUpdatedAt.String()
	}
	check := func(build builder.Build) {
		t.Helper()
		for _, s := range build.Selections {
			if s.PriceTomans == nil || s.PriceUpdatedAt == nil || s.PriceUpdatedAt.String() != stamp[s.CustomName] {
				t.Fatalf("%s lost its price or timestamp: %+v", s.CustomName, s)
			}
		}
	}
	swapped, err := db.SaveBuild(ctx, owner, first.ID, builder.BuildInput{Name: "Ids", Schema: 2, Selections: []builder.SelectionInput{
		manual(builder.Storage, "B", 3_000_000, 0, false),
		manual(builder.Storage, "A", 5_000_000, 0, false),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if names := storageNames(swapped); len(names) != 2 || names[0] != "B" {
		t.Fatalf("order %v", names)
	}
	check(swapped)
	only, err := db.SaveBuild(ctx, owner, first.ID, builder.BuildInput{Name: "Ids", Schema: 2, Selections: []builder.SelectionInput{
		manual(builder.Storage, "B", 3_000_000, 0, false),
	}})
	if err != nil {
		t.Fatal(err)
	}
	check(only)
}

func TestDatabaseRejectsBadPositionAndQuantity(t *testing.T) {
	ctx := context.Background()
	db, owner, _ := openWithOwner(t)
	saved, err := db.SaveBuild(ctx, owner, "", builder.BuildInput{Name: "Bad"})
	if err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO build_selections(build_id,category,custom_name,specs,price_source,position,quantity) VALUES($1,$2,'x','{}','manual',$3,$4)`
	for _, row := range [][]any{{"storage", 3, 1}, {"memory", 0, 4}} {
		if err := db.ExecForTest(ctx, insert, saved.ID, row[0], row[1], row[2]); err != nil {
			t.Fatalf("valid row %v refused: %v", row, err)
		}
	}
	for name, row := range map[string][]any{
		"cpu position 1":     {"cpu", 1, 1},
		"storage quantity 2": {"storage", 0, 2},
		"memory quantity 5":  {"memory", 0, 5},
		"storage position 4": {"storage", 4, 1},
	} {
		err := db.ExecForTest(ctx, insert, saved.ID, row[0], row[1], row[2])
		if err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
