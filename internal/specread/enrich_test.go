package specread

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

type fakeWeb func(context.Context, builder.Category, string, []string) (builder.Specs, string, error)

func (f fakeWeb) Lookup(ctx context.Context, category builder.Category, title string, fields []string) (builder.Specs, string, error) {
	return f(ctx, category, title, fields)
}

func TestWebFieldsPersistAndAreReused(t *testing.T) {
	store := newMemStore()
	const source = "https://www.amd.com/catalog/processor"
	calls := 0
	reader := NewReader(Options{Store: store, Chat: &fakeChat{reply: `{"powerWatts":88}`},
		Web: fakeWeb(func(_ context.Context, category builder.Category, _ string, fields []string) (builder.Specs, string, error) {
			calls++
			// The maker's site is asked first for every missing field; the
			// model reads the table only for what the site did not give.
			if category != builder.CPU || !reflect.DeepEqual(fields, []string{"powerWatts", "integratedGraphics"}) {
				t.Errorf("web lookup category %s, fields %v", category, fields)
			}
			return builder.Specs{IntegratedGraphics: boolPtr(true)}, source, nil
		}),
	})
	var loads counter
	ctx := context.Background()
	unnamed := ryzenSpecs
	unnamed.Title = "AMD processor" // a title that names the model fixes its graphics
	got, err := reader.ReadWithWeb(ctx, dk(22), builder.CPU, loads.load(unnamed, nil), func() bool { return true })
	if err != nil || got.SourceURL != source || !reflect.DeepEqual(got.FieldSources,
		map[string]string{"socket": "parsed", "powerWatts": "table", "integratedGraphics": "web"}) {
		t.Fatalf("read = %+v, %v", got, err)
	}
	got, err = reader.ReadWithWeb(ctx, dk(22), builder.CPU, loads.load(shop.ProductSpecs{}, nil), func() bool { return false })
	if err != nil || got.SourceURL != source || calls != 1 || loads.n.Load() != 1 {
		t.Fatalf("reuse = %+v, %v; %d lookups and %d loads", got, err, calls, loads.n.Load())
	}
}

func TestLiveWebLookup(t *testing.T) {
	if os.Getenv("OPENAI_LIVE") != "1" {
		t.Skip("set OPENAI_LIVE=1 with the relay configuration")
	}
	client, err := llm.New(llm.Options{BaseURL: os.Getenv("OPENAI_BASE_URL"),
		APIKey: os.Getenv("OPENAI_API_KEY"), Model: os.Getenv("OPENAI_MODEL"), ProxyURL: os.Getenv("OPENAI_PROXY_URL"),
		Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatal("relay settings rejected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), webTimeout)
	defer cancel()
	specs, source, err := NewWebLookup(client, nil).Lookup(ctx, builder.Motherboard,
		"GIGABYTE B760M DS3H DDR4 motherboard", []string{"socket", "memory", "formFactor"})
	if err != nil {
		t.Fatal(err)
	}
	if specs.Socket != "LGA1700" || specs.Memory != "DDR4" || specs.FormFactor != "MATX" || source == "" {
		t.Fatalf("unexpected specs or missing source: %+v, sourced=%t", specs, source != "")
	}
}

func TestShortDeadlineDefersWebRead(t *testing.T) {
	store := newMemStore()
	store.saved = make(chan Cached, 1)
	reader := NewReader(Options{Store: store, Web: fakeWeb(func(context.Context, builder.Category, string, []string) (builder.Specs, string, error) {
		return builder.Specs{Wattage: 650}, "https://www.corsair.com/power", nil
	})})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	worker, stop := context.WithCancel(context.Background())
	defer stop()
	go reader.RunWebQueue(worker, func() bool { return true })
	got := reader.Enrich(ctx, dk(23), builder.Power, "Corsair power supply", Result{MatchesCategory: true}, func() bool {
		t.Error("short request consumed the interactive quota")
		return false
	})
	if got.Specs.Wattage != 0 {
		t.Fatal("background result returned to the short request")
	}
	select {
	case row := <-store.saved:
		if row.Specs.Wattage != 650 || row.FieldSources["wattage"] != "web" {
			t.Fatalf("background row = %+v", row)
		}
	case <-ctx.Done():
		t.Fatal("deferred lookup did not store the field")
	}
}
