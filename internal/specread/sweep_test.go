package specread

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

type fakeParts struct {
	list []StoredPart
	read []int64
}

func (f *fakeParts) PartsToRead(context.Context, time.Duration, time.Duration, int) ([]StoredPart, error) {
	return f.list, nil
}
func (f *fakeParts) PartRead(_ context.Context, id int64) error {
	f.read = append(f.read, id)
	return nil
}

type fakeTables map[string]shop.ProductSpecs

func (f fakeTables) Specs(_ context.Context, ref shop.Ref) (shop.ProductSpecs, error) {
	if table, ok := f[ref.ID]; ok {
		return table, nil
	}
	return shop.ProductSpecs{}, shop.ErrUnavailable
}

// Production, 2026-12-18: 197 stored parts and none with specs, so the builder
// had too little information to check any of them.
func TestSweepReadsStoredParts(t *testing.T) {
	green := shop.ProductSpecs{Title: "کیس کامپیوتر گرین مدل AVA", Rows: []shop.SpecRow{{Title: "سازگاری با مادربرد", Value: "ATX, Micro-ATX"}}}
	card := shop.ProductSpecs{Title: "کارت گرافیک مدل X100"}
	tables := fakeTables{"2": green, "4": card}
	parts := &fakeParts{list: []StoredPart{
		{1, builder.Case, "AVA", []shop.Ref{dk(1), dk(2)}}, // the first shop does not answer
		{2, builder.Case, "silent", []shop.Ref{dk(3)}},
		{3, builder.Graphics, "X100", []shop.Ref{dk(4)}},
	}}
	run := func(allowed bool, err error) (*memStore, int) {
		parts.read = nil
		store, lookups := newMemStore(), 0
		r := NewReader(Options{Store: store, Tables: tables, Chat: &fakeChat{err: errors.New("down")}, Now: func() time.Time { return testNow },
			Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
				lookups++
				if err != nil {
					return builder.Specs{}, "", err
				}
				return builder.Specs{PowerWatts: 115}, "https://maker.example/x100", nil
			})})
		gaps, _ := r.sweepTables(context.Background(), parts)
		r.sweepGaps(context.Background(), parts, gaps, func() bool { return allowed })
		return store, lookups
	}

	store, lookups := run(true, nil)
	if row, _ := store.row(dk(2), builder.Case); !slices.Equal(row.Specs.FormFactors, []string{"ATX", "MATX"}) {
		t.Errorf("case: %+v", row)
	}
	if row, _ := store.row(dk(4), builder.Graphics); row.Specs.PowerWatts != 115 || lookups != 1 {
		t.Errorf("card: %+v after %d lookups", row, lookups)
	}
	if !slices.Equal(parts.read, []int64{1, 3}) {
		t.Errorf("read %v", parts.read)
	}

	// Without budget, or while the relay is down, tables are still read and
	// the rest is left for later.
	for name, c := range map[string]struct {
		allowed bool
		err     error
	}{"no budget": {false, nil}, "relay down": {true, errors.New("down")}} {
		run(c.allowed, c.err)
		if !slices.Equal(parts.read, []int64{1}) {
			t.Errorf("%s: read %v", name, parts.read)
		}
	}
}

func TestBoardNameCountsBeforeTheTable(t *testing.T) {
	res := fromTitle(builder.Motherboard, "مادربرد ایسوس مدل PRIME B760M-A WIFI D4", Result{MatchesCategory: true, Specs: builder.Specs{FormFactor: "ATX"}})
	if res.Specs.FormFactor != "MATX" || res.Specs.Memory != "DDR4" {
		t.Fatalf("%+v", res.Specs)
	}
}
