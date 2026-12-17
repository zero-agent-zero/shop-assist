package specread

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

type fakeParts struct {
	list []StoredPart
	read map[int64]bool // part → the maker was asked
}

func (f *fakeParts) PartsToRead(context.Context, time.Duration, time.Duration, int) ([]StoredPart, error) {
	return f.list, nil
}
func (f *fakeParts) PartRead(_ context.Context, id int64, makerAsked bool) error {
	f.read[id] = makerAsked
	return nil
}

type fakeTables map[string]shop.ProductSpecs

func (f fakeTables) Specs(_ context.Context, ref shop.Ref) (shop.ProductSpecs, error) {
	if table, ok := f[ref.ID]; ok {
		return table, nil
	}
	return shop.ProductSpecs{}, shop.ErrUnavailable
}

const makerPage = "https://www.corsair.com/part"

// The maker's site comes first for every spec; the shops' tables give what it
// does not have, and what stands in until it is asked.
func TestSweepTakesSpecsFromTheMakerThenTheShops(t *testing.T) {
	tables := fakeTables{
		"2": {Title: "کیس کامپیوتر گرین مدل AVA", Rows: []shop.SpecRow{{Title: "سازگاری با مادربرد", Value: "ATX, Micro-ATX"}}},
		"4": {Title: "منبع تغذیه کورسیر مدل CX650", Rows: []shop.SpecRow{{Title: "توان خروجی", Value: "600 وات"}}},
		"5": {Title: "مادربرد ایسوس مدل PRIME B760M-A D4", Rows: []shop.SpecRow{{Title: "سوکت", Value: "LGA 1700"}, {Title: "تعداد اسلات رم", Value: "4"}}},
	}
	maker := map[string]builder.Specs{
		"CX650":   {Wattage: 650},
		"B760M-A": {Socket: "LGA1851", Memory: "DDR5", FormFactor: "ATX", MemorySlots: 2, M2Slots: 3}, // another board's page
		"A500":    {Sockets: []string{"AM5"}},
	}
	parts := &fakeParts{list: []StoredPart{
		{ID: 1, Category: builder.Case, Title: "AVA", Refs: []shop.Ref{dk(1), dk(2)}}, // the first shop does not answer
		{ID: 2, Category: builder.Power, Title: "CX650", Refs: []shop.Ref{dk(4)}},
		{ID: 3, Category: builder.Motherboard, Title: "PRIME B760M-A D4", Refs: []shop.Ref{dk(5)}},
		{ID: 4, Category: builder.Cooler, Title: "A500", Refs: []shop.Ref{dk(6)}}, // no shop answers
	}}
	run := func(allowed bool, webErr error) (store *memStore, asked map[string][]string) {
		parts.read, asked, store = map[int64]bool{}, map[string][]string{}, newMemStore()
		r := NewReader(Options{Store: store, Tables: tables, Chat: &fakeChat{err: errors.New("down")}, Now: func() time.Time { return testNow },
			Web: fakeWeb(func(_ context.Context, _ builder.Category, title string, fields []string) (builder.Specs, string, error) {
				asked[title] = fields
				if webErr != nil {
					return builder.Specs{}, "", webErr
				}
				for name, specs := range maker {
					if strings.Contains(title, name) {
						return specs, makerPage, nil
					}
				}
				return builder.Specs{}, "", nil
			})})
		waiting, _ := r.sweepTables(context.Background(), parts)
		for len(waiting) > 0 {
			waiting = r.sweepMaker(context.Background(), parts, waiting, func() bool { return allowed })
		}
		return store, asked
	}

	store, asked := run(true, nil)
	if row, _ := store.row(dk(4), builder.Power); row.Specs.Wattage != 650 || row.FieldSources["wattage"] != "web" || row.SourceURL != makerPage {
		t.Errorf("the maker's value did not replace the shop's: %+v", row)
	}
	if row, _ := store.row(dk(2), builder.Case); !slices.Equal(row.Specs.FormFactors, []string{"ATX", "MATX"}) || row.FieldSources["formFactors"] != "parsed" {
		t.Errorf("shop data was not kept when the maker has nothing: %+v", row)
	}
	if row, _ := store.row(dk(5), builder.Motherboard); row.Specs.Socket != "LGA1700" || row.Specs.Memory != "DDR4" || row.Specs.FormFactor != "MATX" || row.Specs.M2Slots != 0 {
		t.Errorf("took another board's page: %+v", row)
	}
	if row, _ := store.row(dk(6), builder.Cooler); !slices.Equal(row.Specs.Sockets, []string{"AM5"}) {
		t.Errorf("the maker needs no shop: %+v", row)
	}
	if len(asked) != 4 || len(asked["مادربرد ایسوس مدل PRIME B760M-A D4"]) != 5 {
		t.Errorf("asked %v", asked)
	}
	// The board still has gaps the model could not read from the table.
	if want := map[int64]bool{1: true, 2: true, 4: true}; !maps.Equal(parts.read, want) {
		t.Errorf("read %v", parts.read)
	}

	// Without budget, or while the relay is down, the shops' values stand in
	// and every part is asked for again later.
	for name, c := range map[string]struct {
		allowed bool
		err     error
	}{"no budget": {false, nil}, "relay down": {true, errors.New("down")}} {
		store, _ := run(c.allowed, c.err)
		if row, _ := store.row(dk(4), builder.Power); row.Specs.Wattage != 600 || len(parts.read) != 0 {
			t.Errorf("%s: %+v, read %v", name, row, parts.read)
		}
	}

	// A part is asked for once.
	for i := range parts.list {
		parts.list[i].MakerAsked = true
	}
	if _, asked := run(true, nil); asked["منبع تغذیه کورسیر مدل CX650"] != nil {
		t.Errorf("asked again: %v", asked)
	}
}

func TestBoardNameCountsBeforeTheTable(t *testing.T) {
	res := fromTitle(builder.Motherboard, "مادربرد ایسوس مدل PRIME B760M-A WIFI D4", Result{MatchesCategory: true, Specs: builder.Specs{FormFactor: "ATX"}})
	if res.Specs.FormFactor != "MATX" || res.Specs.Memory != "DDR4" {
		t.Fatalf("%+v", res.Specs)
	}
}
