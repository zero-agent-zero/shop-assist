package specread

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

func TestGPUChipFromDigikalaTitles(t *testing.T) {
	for title, want := range map[string]string{
		"کارت گرافیک ایسوس مدل Dual GeForce RTX 3050 V2 OC Edition 8GB":                   "rtx 3050 8gb",
		"کارت گرافیک ایسوس مدل Dual GeForce RTX 3050 OC Edition 6GB":                      "rtx 3050 6gb",
		"کارت گرافیک مبتنی بر NVIDIA گیگابایت مدل GeForce RTX™ 3050 WINDFORCE OC 6G":      "rtx 3050 6gb",
		"کارت گرافیک MSI مدل AMD Radeon RX 6600 ARMOR با حافظه ۸ گیگابایت GDDR6":          "rx 6600 8gb",
		"کارت گرافیک MSI مدل AMD Radeon RX 6800 GAMING X TRIO با حافظه ۱۶ گیگابایت GDDR6": "rx 6800 16gb",
		"کارت گرافیک ایکس اف ایکس مدل RX 580 OC+ GTS 3X Black Edition 8GB":                "rx 580 8gb",
		"کارت گرافیک مدل Radeon RX 590 GME 8GB":                                           "rx 590 8gb",
		"کارت گرافیک گیگابایت مدل GT 1030 Low Profile D4 2G GV-N1030D4-2GL":               "gt 1030 2gb",
		"کارت گرافیک مبتنی بر NVIDIA ایسوس مدل Dual RTX 5060 OC 8GB":                      "rtx 5060 8gb",
		"MSI GeForce RTX 4060 Ti 16G VENTUS":                                              "rtx 4060 ti 16gb",
		"Sapphire PULSE RX 7900 XTX 24GB":                                                 "rx 7900 xtx 24gb",
		"ASRock Intel Arc A750 Challenger 8GB":                                            "arc a750 8gb",
		"Asus Dual GeForce RTX 3060 V2 OC Edition 12GB GDDR6 Graphic Card":                "rtx 3060 12gb",
		"کارت گرافیک بدون نام":                                                            "",
	} {
		if got := GPUChip(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

func TestOnlyChipMakersSetChipPower(t *testing.T) {
	for source, want := range map[string]bool{
		"https://www.nvidia.com/en-us/geforce/graphics-cards/30-series/rtx-3050/": true,
		"https://www.amd.com/en/products/graphics/amd-radeon-rx-6600":             true,
		"https://www.asus.com/motherboards-components/graphics-cards/dual/":       false,
		"http://www.nvidia.com/x": false,
	} {
		if got := chipMakerSource(source); got != want {
			t.Errorf("%s: %v", source, got)
		}
	}
}

type chipMemStore struct {
	*memStore
	mu    sync.Mutex
	chips map[string]int
}

func (s *chipMemStore) ChipPower(_ context.Context, chip string) (int, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.chips[chip]
	return w, "https://www.nvidia.com/rtx-3050", ok, nil
}

func (s *chipMemStore) SaveChipPower(_ context.Context, chip string, watts int, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chips[chip] = watts
	return nil
}

func gpuTable(title string) shop.ProductSpecs {
	return shop.ProductSpecs{Title: title, Rows: []shop.SpecRow{{Title: "حافظه", Value: "8 گیگابایت"}}}
}

func TestGraphicsPowerComesFromWebThenChipNeverTheTable(t *testing.T) {
	store := &chipMemStore{memStore: newMemStore(), chips: map[string]int{}}
	chat := &fakeChat{reply: `{"powerWatts":550}`}
	var lookups atomic.Int32
	reader := NewReader(Options{Store: store, Chat: chat,
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			lookups.Add(1)
			return builder.Specs{PowerWatts: 130}, "https://www.nvidia.com/en-us/geforce/graphics-cards/30-series/rtx-3050/", nil
		})})
	allow := func() bool { return true }
	ctx := context.Background()
	var loads counter

	got, err := reader.ReadWithWeb(ctx, dk(1), builder.Graphics, loads.load(gpuTable("ASUS Dual RTX 3050 V2 OC 8GB"), nil), allow)
	if err != nil || got.Specs.PowerWatts != 130 || got.FieldSources["powerWatts"] != "web" {
		t.Fatalf("first card: %+v %v", got, err)
	}
	if store.chips["rtx 3050 8gb"] != 130 {
		t.Fatalf("chip not saved: %v", store.chips)
	}
	// Another listing of the same chip needs no lookup and no model call.
	got, err = reader.Read(ctx, dk(2), builder.Graphics, loads.load(gpuTable("MSI GeForce RTX 3050 VENTUS 2X 8G OC"), nil), allow)
	if err != nil || got.Specs.PowerWatts != 130 || lookups.Load() != 1 || chat.calls.Load() != 0 {
		t.Fatalf("second card: %+v %v; %d lookups, %d model calls", got, err, lookups.Load(), chat.calls.Load())
	}
	// A different version of the chip is not mixed up with it.
	got, _ = reader.Preview(ctx, dk(3), builder.Graphics, loads.load(gpuTable("Gigabyte RTX 3050 WINDFORCE OC 6G"), nil))
	if got.Specs.PowerWatts != 0 || chat.calls.Load() != 0 {
		t.Fatalf("6GB card took the 8GB figure: %+v", got.Specs)
	}
}

func TestCardMakerFigureIsNotSavedForTheChip(t *testing.T) {
	store := &chipMemStore{memStore: newMemStore(), chips: map[string]int{}}
	reader := NewReader(Options{Store: store, Chat: &fakeChat{},
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			return builder.Specs{PowerWatts: 150}, "https://www.asus.com/rtx3050-oc/techspec/", nil
		})})
	var loads counter
	got, err := reader.ReadWithWeb(context.Background(), dk(1), builder.Graphics, loads.load(gpuTable("ASUS TUF RTX 3050 OC 8GB"), nil), func() bool { return true })
	if err != nil || got.Specs.PowerWatts != 150 || len(store.chips) != 0 {
		t.Fatalf("%+v %v chips %v", got, err, store.chips)
	}
}

func TestLookupThatFoundNothingIsNotRepeated(t *testing.T) {
	var lookups atomic.Int32
	reader := NewReader(Options{Store: newMemStore(), Chat: &fakeChat{reply: `{}`},
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			lookups.Add(1)
			return builder.Specs{}, "", nil
		})})
	var loads counter
	for range 3 {
		reader.ReadWithWeb(context.Background(), dk(1), builder.Graphics, loads.load(gpuTable("Unbranded RX 580 8GB"), nil), func() bool { return true })
	}
	if lookups.Load() != 1 {
		t.Fatalf("%d lookups", lookups.Load())
	}
}

func TestPreviewQueuesLookupForMissingFields(t *testing.T) {
	store := &chipMemStore{memStore: newMemStore(), chips: map[string]int{}}
	store.saved = make(chan Cached, 4)
	reader := NewReader(Options{Store: store, Chat: &fakeChat{},
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			return builder.Specs{PowerWatts: 130}, "https://www.nvidia.com/rtx-3050/", nil
		})})
	worker, stop := context.WithCancel(context.Background())
	defer stop()
	go reader.RunWebQueue(worker, func() bool { return true })
	var loads counter
	got, err := reader.Preview(context.Background(), dk(7), builder.Graphics, loads.load(gpuTable("ASUS Dual RTX 3050 8GB"), nil))
	if err != nil || got.Specs.PowerWatts != 0 {
		t.Fatalf("preview waited for the web: %+v %v", got, err)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case row := <-store.saved:
			if row.Specs.PowerWatts == 130 {
				return
			}
		case <-deadline:
			t.Fatal("background lookup did not store the figure")
		}
	}
}

type tableFunc func(context.Context, shop.Ref) (shop.ProductSpecs, error)

func (f tableFunc) Specs(ctx context.Context, id shop.Ref) (shop.ProductSpecs, error) {
	return f(ctx, id)
}

// A part the maker sites have nothing for gets its specs from Digikala's
// table instead, once; both facts are stored with the part.
func TestWebMissFallsBackToDigikalaTableOnce(t *testing.T) {
	store := newMemStore()
	chat := &fakeChat{reply: `{"matchesCategory":true,"wattage":500}`}
	var lookups atomic.Int32
	reader := NewReader(Options{Store: store, Chat: chat, Now: func() time.Time { return testNow },
		Tables: tableFunc(func(context.Context, shop.Ref) (shop.ProductSpecs, error) {
			return shop.ProductSpecs{Title: "Data Plus PSU 500", Rows: []shop.SpecRow{{Title: "توان", Value: "پانصد"}}}, nil
		}),
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			lookups.Add(1)
			return builder.Specs{}, "", nil
		})})
	allow := func() bool { return true }
	reader.processWeb(context.Background(), webJob{ref: dk(9), category: builder.Power, title: "Data Plus PSU 500", result: Result{MatchesCategory: true}}, allow)
	row, ok := store.row(dk(9), builder.Power)
	if !ok || row.Specs.Wattage != 500 || row.FieldSources["wattage"] != "table" || row.WebMissAt == nil || row.TableReadAt == nil {
		t.Fatalf("stored %+v", row)
	}
	// Later reads, even by a new Reader after a restart, repeat neither.
	again := NewReader(Options{Store: store, Chat: chat, Now: func() time.Time { return testNow.Add(time.Hour) },
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			lookups.Add(1)
			return builder.Specs{}, "", nil
		})})
	got, err := again.ReadWithWeb(context.Background(), dk(9), builder.Power, func(context.Context) (shop.ProductSpecs, error) {
		t.Fatal("table loaded again")
		return shop.ProductSpecs{}, nil
	}, allow)
	if err != nil || got.Specs.Wattage != 500 || lookups.Load() != 1 || chat.calls.Load() != 1 {
		t.Fatalf("%+v %v; %d lookups, %d model calls", got, err, lookups.Load(), chat.calls.Load())
	}
}

func TestStoredWebMissExpiresOrResetsWithNewSites(t *testing.T) {
	r := NewReader(Options{Now: func() time.Time { return testNow }})
	r.domainsKey = "now"
	for name, tc := range map[string]struct {
		res  Result
		want bool
	}{
		"recent":          {Result{WebMissAt: testNow.Add(-24 * time.Hour), WebMissKey: "now"}, true},
		"after 30 days":   {Result{WebMissAt: testNow.Add(-31 * 24 * time.Hour), WebMissKey: "now"}, false},
		"sites changed":   {Result{WebMissAt: testNow.Add(-time.Hour), WebMissKey: "before"}, false},
		"never looked up": {Result{}, false},
	} {
		if got := r.webMissed(tc.res); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestGraphicsPowerReadFromTableOnlyAfterWebMiss(t *testing.T) {
	r := NewReader(Options{Web: fakeWeb(nil), Now: func() time.Time { return testNow }})
	if got := r.tableGaps(builder.Graphics, Result{MatchesCategory: true}); len(got) != 0 {
		t.Fatalf("before a miss: %v", got)
	}
	missed := Result{MatchesCategory: true, WebMissAt: testNow, WebMissKey: r.domainsKey}
	if got := r.tableGaps(builder.Graphics, missed); len(got) != 1 || got[0] != "powerWatts" {
		t.Fatalf("after a miss: %v", got)
	}
	missed.TableReadAt = testNow
	if got := r.tableGaps(builder.Graphics, missed); len(got) != 0 {
		t.Fatalf("after the table read: %v", got)
	}
}

func TestDomainsKeyChangesWithSites(t *testing.T) {
	a, b := NewWebLookup(nil, nil).DomainsKey(), NewWebLookup(nil, []string{"example-maker.com"}).DomainsKey()
	if a == "" || a == b || a != NewWebLookup(nil, nil).DomainsKey() {
		t.Fatalf("keys %q %q", a, b)
	}
}

// The miss is stored even when nothing at all is known about the part yet and
// the table read after it fails: the next try reads the table, not the web.
func TestWebMissIsStoredForPartWithNoSpecs(t *testing.T) {
	store := newMemStore()
	var lookups atomic.Int32
	reader := NewReader(Options{Store: store, Chat: &fakeChat{err: errors.New("relay stalled")}, Now: func() time.Time { return testNow },
		Tables: tableFunc(func(context.Context, shop.Ref) (shop.ProductSpecs, error) {
			return shop.ProductSpecs{Title: "Cooler A200"}, nil
		}),
		Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
			lookups.Add(1)
			return builder.Specs{}, "", nil
		})})
	reader.processWeb(context.Background(), webJob{ref: dk(5), category: builder.Cooler, title: "Cooler A200", result: Result{MatchesCategory: true}}, func() bool { return true })
	row, ok := store.row(dk(5), builder.Cooler)
	if !ok || row.WebMissAt == nil || row.TableReadAt != nil {
		t.Fatalf("stored %+v (ok=%v)", row, ok)
	}
}
