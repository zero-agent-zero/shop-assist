package specparse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

func TestParseCapturedTables(t *testing.T) {
	files, err := filepath.Glob("testdata/*/*.want.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("find captured tables: %v", err)
	}
	full, total := map[builder.Category]int{}, map[builder.Category]int{}
	for _, path := range files {
		category := builder.Category(filepath.Base(filepath.Dir(path)))
		total[category]++
		t.Run(filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path), func(t *testing.T) {
			var table fixture
			readJSON(t, strings.TrimSuffix(path, ".want.json")+".json", &table)
			var want builder.Specs
			readJSON(t, path, &want)
			got, fields := Parse(category, table.rows())
			checkSpecs(t, got, fields, want)
			if len(fields) == len(Needed(category)) {
				full[category]++
			}
		})
	}
	for _, category := range builder.Categories {
		t.Logf("%s: %d/%d fully parsed", category, full[category], total[category])
	}
}

func readJSON(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func checkSpecs(t *testing.T, got builder.Specs, fields []string, want builder.Specs) {
	t.Helper()
	wantFields := builder.PresentFields(want)
	if want.IntegratedGraphics != nil {
		wantFields = append(wantFields, "integratedGraphics")
	}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(fields, wantFields) {
		gotJSON, _ := json.Marshal(got)
		wantJSON, _ := json.Marshal(want)
		t.Errorf("got %s, fields %v; want %s, fields %v", gotJSON, fields, wantJSON, wantFields)
	}
}

func TestParseRows(t *testing.T) {
	no, yes := false, true
	for _, tc := range []struct {
		name     string
		category builder.Category
		rows     []pricing.SpecRow
		want     builder.Specs
	}{
		{"socket with space", builder.CPU, rows("سوکت", "LGA 1700"), builder.Specs{Socket: "LGA1700"}},
		{"two sockets", builder.CPU, rows("سوکت", "AM4, AM5"), builder.Specs{}},
		{"shorthand Intel sockets", builder.CPU, rows("Socket", "LGA1700, 1200"), builder.Specs{}},
		{"shorthand AMD sockets", builder.CPU, rows("Socket", "AM4/5"), builder.Specs{}},
		{"HTML-escaped socket delimiter", builder.CPU, rows("Socket", "AM4&#47;5"), builder.Specs{}},
		{"unknown second socket", builder.CPU, rows("سوکت", "AM5 / LGA9999"), builder.Specs{}},
		{"cooler label on CPU", builder.CPU, rows("سوکت های پشتیبانی", "AM5"), builder.Specs{}},
		{"cooler list", builder.Cooler, rows("سوکت های پشتیبانی", "AM4، AM5، LGA1700، LGA1851"), builder.Specs{Sockets: []string{"AM4", "AM5", "LGA1700", "LGA1851"}}},
		{"two memory generations", builder.Motherboard, rows("نوع حافظه", "DDR4, DDR5"), builder.Specs{}},
		{"shorthand memory generations", builder.Motherboard, rows("Memory Type", "DDR4/5"), builder.Specs{}},
		{"spaced memory generations", builder.Motherboard, rows("Memory Type", "DDR4 / DDR 5"), builder.Specs{}},
		{"spaced memory generation", builder.Memory, rows("Memory Type", "DDR 5"), builder.Specs{Memory: "DDR5"}},
		{"unsupported second memory generation", builder.Memory, rows("Memory Type", "DDR5 or LPDDR5"), builder.Specs{}},
		{"Persian watts", builder.CPU, rows("حداکثر توان مصرفی", "۸۸ وات"), builder.Specs{PowerWatts: 88}},
		{"two wattages", builder.CPU, rows("Max Turbo Power", "65 / 88 W"), builder.Specs{}},
		{"TDP", builder.CPU, rows("توان طراحی حرارتی", "65 وات"), builder.Specs{}},
		{"PSU watts", builder.Power, rows("توان خروجی", "650 وات"), builder.Specs{Wattage: 650}},
		{"capacity TB", builder.Storage, rows("ظرفیت", "1 ترابایت"), builder.Specs{CapacityGB: 1000}},
		{"capacity fractional TB", builder.Storage, rows("Capacity", "1.5 TB"), builder.Specs{CapacityGB: 1500}},
		{"SATA interface alone", builder.Storage, rows("نوع رابط", "SATA 3.0"), builder.Specs{}},
		{"kit", builder.Memory, rows("ظرفیت هر ماژول", "8 گیگابایت", "تعداد ماژول", "2"), builder.Specs{StickGB: 8, Sticks: 2}},
		{"iGPU absent", builder.CPU, rows("پردازنده گرافیکی", "ندارد"), builder.Specs{IntegratedGraphics: &no}},
		{"iGPU named", builder.CPU, rows("پردازنده گرافیکی", "AMD Radeon Graphics"), builder.Specs{IntegratedGraphics: &yes}},
		{"iGPU unknown", builder.CPU, rows("پردازنده گرافیکی", "نامشخص"), builder.Specs{}},
		{"iGPU absent in English", builder.CPU, rows("Integrated Graphics", "No graphics"), builder.Specs{IntegratedGraphics: &no}},
		{"iGPU absent with field label", builder.CPU, rows("Integrated Graphics", "Graphics: None"), builder.Specs{IntegratedGraphics: &no}},
		{"iGPU absent in Persian", builder.CPU, rows("پردازنده گرافیکی", "بدون پردازنده گرافیکی (Graphics)"), builder.Specs{IntegratedGraphics: &no}},
		{"iGPU name without a model", builder.CPU, rows("Integrated Graphics", "Graphics"), builder.Specs{}},
		{"iGPU name in a disclaimer", builder.CPU, rows("Integrated Graphics", "Does not include Radeon Graphics"), builder.Specs{}},
		{"unknown label", builder.Case, rows("رنگ", "مشکی"), builder.Specs{}},
		{"invalid socket", builder.CPU, rows("سوکت", "LGA9999"), builder.Specs{}},
		{"invalid count", builder.Motherboard, rows("تعداد اسلات حافظه", "99"), builder.Specs{}},
		{"normalized English label", builder.Motherboard, rows("  Board   FORM FACTOR  ", "Micro ATX"), builder.Specs{FormFactor: "MATX"}},
		{"invalid first row", builder.CPU, rows("سوکت", "unknown", "Socket", "AM5"), builder.Specs{Socket: "AM5"}},
		{"recommended PSU", builder.Graphics, rows("حداقل منبع تغذیه مورد نیاز", "650W"), builder.Specs{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, fields := Parse(tc.category, tc.rows)
			checkSpecs(t, got, fields, tc.want)
		})
	}
}

func rows(pairs ...string) []pricing.SpecRow {
	var out []pricing.SpecRow
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, pricing.SpecRow{Title: pairs[i], Value: pairs[i+1]})
	}
	return out
}
