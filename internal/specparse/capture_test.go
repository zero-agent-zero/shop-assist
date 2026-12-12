package specparse

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/shop/digikala"
)

// fixtureRow and fixture are the testdata format of a captured spec table.
type fixtureRow struct {
	Group string `json:"group"`
	Title string `json:"title"`
	Value string `json:"value"`
}

type fixture struct {
	ProductID int64        `json:"productId"`
	Title     string       `json:"title"`
	Rows      []fixtureRow `json:"rows"`
}

func (f fixture) rows() []shop.SpecRow {
	out := make([]shop.SpecRow, len(f.Rows))
	for i, r := range f.Rows {
		out[i] = shop.SpecRow{Group: r.Group, Title: r.Title, Value: r.Value}
	}
	return out
}

// captureQueries are the live searches per category; each keeps up to
// capturePerQuery sellable products with a spec table.
var captureQueries = map[builder.Category][]string{
	builder.CPU:         {"پردازنده AMD Ryzen", "پردازنده Intel Core"},
	builder.Motherboard: {"مادربرد AM5", "مادربرد LGA1700", "مادربرد DDR4", "مادربرد ایسوس B650", "مادربرد ام اس آی B650", "مادربرد گیگابایت B550", "مادربرد AMD", "مادربرد سوکت AM4"},
	builder.Memory:      {"رم کامپیوتر DDR5", "رم کامپیوتر DDR4 دو ماژول", "رم کامپیوتر دو کاناله 32 گیگابایت"},
	builder.Storage:     {"اس اس دی NVMe", "اس اس دی SATA", "هارد دیسک اینترنال"},
	builder.Graphics:    {"کارت گرافیک RTX", "کارت گرافیک Radeon"},
	builder.Power:       {"منبع تغذیه کامپیوتر", "منبع تغذیه گرین", "منبع تغذیه کورسیر"},
	builder.Case:        {"کیس کامپیوتر", "کیس گرین", "کیس دیپ کول"},
	builder.Cooler:      {"خنک کننده پردازنده", "خنک کننده پردازنده دیپ کول", "خنک کننده مایع پردازنده"},
}

const capturePerQuery = 2

// TestCaptureSpecTables writes live Digikala spec tables to testdata. It is
// a tool, not a check: it runs only with DIGIKALA_LIVE=1 CAPTURE=1. Its output
// needs a person's review: Digikala searches also return other products (a
// laptop battery for "motherboard", switches for "liquid cooler"), which must
// be deleted or moved to their category, and each kept table needs a
// hand-written <id>.want.json.
func TestCaptureSpecTables(t *testing.T) {
	if os.Getenv("DIGIKALA_LIVE") != "1" || os.Getenv("CAPTURE") != "1" {
		t.Skip("set DIGIKALA_LIVE=1 CAPTURE=1 to capture live spec tables")
	}
	base := os.Getenv("DIGIKALA_BASE_URL")
	if base == "" {
		base = "https://api.digikala.com"
	}
	client, err := digikala.New(digikala.Options{BaseURL: base, ProxyURL: os.Getenv("SHOP_DIGIKALA_PROXY_URL"), Timeout: 15 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for category, queries := range captureQueries {
		dir := filepath.Join("testdata", string(category))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		saved := 0
		seen := map[string]bool{}
		for _, query := range queries {
			found, err := client.Search(ctx, query)
			if err != nil {
				t.Errorf("%s: search %q: %v", category, query, err)
				continue
			}
			kept := 0
			for _, p := range found {
				if kept == capturePerQuery {
					break
				}
				if seen[p.Ref.ID] || !p.InStock || p.PriceTomans == nil {
					continue
				}
				seen[p.Ref.ID] = true
				specs, err := client.Specs(ctx, p.Ref.ID)
				if err != nil || len(specs.Rows) == 0 {
					continue
				}
				id, _ := strconv.ParseInt(p.Ref.ID, 10, 64)
				f := fixture{ProductID: id, Title: specs.Title}
				for _, r := range specs.Rows {
					f.Rows = append(f.Rows, fixtureRow{r.Group, r.Title, r.Value})
				}
				raw, _ := json.MarshalIndent(f, "", "  ")
				if err := os.WriteFile(filepath.Join(dir, p.Ref.ID+".json"), append(raw, '\n'), 0o644); err != nil {
					t.Fatal(err)
				}
				kept++
				saved++
			}
		}
		t.Logf("%s: saved %d tables", category, saved)
		if saved == 0 {
			t.Errorf("%s: no spec tables captured", category)
		}
	}
}

// TestWantFilesAreValidSpecs checks the hand-written expected values: each
// captured table has one, and each decodes strictly into builder.Specs, is
// already normalized and passes the category's validation.
func TestWantFilesAreValidSpecs(t *testing.T) {
	tables, _ := filepath.Glob("testdata/*/*.json")
	n := 0
	for _, path := range tables {
		if strings.HasSuffix(path, ".want.json") {
			continue
		}
		n++
		wantPath := strings.TrimSuffix(path, ".json") + ".want.json"
		raw, err := os.ReadFile(wantPath)
		if err != nil {
			t.Errorf("%s: no expected values: %v", path, err)
			continue
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		var want builder.Specs
		if err := dec.Decode(&want); err != nil {
			t.Errorf("%s: %v", wantPath, err)
			continue
		}
		category := builder.Category(filepath.Base(filepath.Dir(path)))
		if !reflect.DeepEqual(builder.NormalizeSpecs(want), want) {
			t.Errorf("%s: not normalized", wantPath)
		}
		if err := builder.ValidateSpecs(category, want); err != nil {
			t.Errorf("%s: %v", wantPath, err)
		}
	}
	if n == 0 {
		t.Fatal("no captured tables in testdata")
	}
}

// TestListLabels prints every row title per category in testdata, with how
// many tables use it. It runs only with LABELS=1.
func TestListLabels(t *testing.T) {
	if os.Getenv("LABELS") != "1" {
		t.Skip("set LABELS=1 to list captured labels")
	}
	files, _ := filepath.Glob("testdata/*/*.json")
	counts := map[string]map[string]int{}
	for _, path := range files {
		if strings.HasSuffix(path, ".want.json") {
			continue
		}
		var f fixture
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &f) != nil {
			t.Fatalf("read %s", path)
		}
		category := filepath.Base(filepath.Dir(path))
		if counts[category] == nil {
			counts[category] = map[string]int{}
		}
		for _, r := range f.Rows {
			counts[category][r.Title]++
		}
	}
	categories := make([]string, 0, len(counts))
	for c := range counts {
		categories = append(categories, c)
	}
	sort.Strings(categories)
	for _, c := range categories {
		titles := make([]string, 0, len(counts[c]))
		for title := range counts[c] {
			titles = append(titles, title)
		}
		sort.Strings(titles)
		for _, title := range titles {
			fmt.Printf("%s\t%d\t%s\n", c, counts[c][title], title)
		}
	}
}
