package partkey

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func TestKeySameCardAcrossShops(t *testing.T) {
	digikala := Key("graphics", "MSI", "MSI GeForce RTX 4060 Ti GAMING X SLIM 16G Graphics Card", "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB")
	technolife := Key("graphics", "", "", "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB GDDR6")
	other := Key("graphics", "", "", "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 8GB")
	if digikala == "" || digikala != Key("graphics", "", "MSI GeForce RTX 4060 Ti Gaming X Slim 16 GB", "") {
		t.Fatalf("digikala key %q", digikala)
	}
	if technolife == "" || other == "" {
		t.Fatalf("keys %q %q", technolife, other)
	}
	// GDDR6 is a different token, so Technolife's longer title is a missed
	// merge, never a wrong one.
	if technolife == other {
		t.Fatal("16 GB and 8 GB share a key")
	}
	same := Key("graphics", "", "", "کارت گرافیک ام اس آی مدل GeForce RTX 4060 Ti GAMING X SLIM 16GB")
	if same != Key("graphics", "MSI", "MSI GeForce RTX 4060 Ti GAMING X SLIM 16G", "") {
		t.Fatalf("%q vs %q", same, digikala)
	}
}

func TestKeyNeedsConfidence(t *testing.T) {
	for _, c := range [][3]string{
		{"graphics", "", "کارت گرافیک ایسوس"},
		{"case", "", "کیس کامپیوتر"},
		{"cpu", "", "Intel CPU"},
	} {
		if k := Key(c[0], c[1], "", c[2]); k != "" {
			t.Errorf("%v gave %q", c, k)
		}
	}
	if Key("", "", "MSI RTX 4060 Ti", "") != "" {
		t.Fatal("key without category")
	}
}

func TestKeyDropsNoise(t *testing.T) {
	a := Key("memory", "Kingston", "Kingston Fury Beast 16GB DDR5 5600MHz RAM", "")
	b := Key("memory", "", "Kingston FURY Beast DDR5 5600MHz 16 GB Memory", "")
	if a == "" || a != b {
		t.Fatalf("%q %q", a, b)
	}
}

func TestConflict(t *testing.T) {
	cases := []struct {
		a, b builder.Specs
		want bool
	}{
		{builder.Specs{CapacityGB: 1000}, builder.Specs{CapacityGB: 2000}, true},
		{builder.Specs{Wattage: 650}, builder.Specs{Wattage: 750}, true},
		{builder.Specs{Socket: "AM5"}, builder.Specs{Socket: "am5"}, false},
		{builder.Specs{Socket: "AM5", Memory: "DDR5"}, builder.Specs{Socket: "AM4", Memory: "DDR4"}, true},
		{builder.Specs{FormFactor: "ATX"}, builder.Specs{FormFactor: "MATX"}, true},
		{builder.Specs{}, builder.Specs{Wattage: 650}, false},
		{builder.Specs{StickGB: 8}, builder.Specs{StickGB: 16}, true},
	}
	for i, c := range cases {
		if got := Conflict(c.a, c.b); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

func TestKeyReadsSizesAndFillerWords(t *testing.T) {
	// "گیگابایت" after a number is a size, not the maker Gigabyte.
	if k := Key("memory", "", "", "رم کامپیوتر کینگستون مدل FURY Beast DDR5 ظرفیت 16 گیگابایت"); strings.Contains(k, "gigabyte") {
		t.Fatalf("size read as maker: %q", k)
	}
	if k := Key("memory", "", "", "رم کامپیوتر گیگابایت مدل AORUS RGB DDR5 GP-ARS16G"); !strings.Contains(k, "gigabyte") {
		t.Fatalf("maker lost: %q", k)
	}
	// Digikala adds "مبتنی بر NVIDIA"; Technolife leaves it out.
	a := Key("graphics", "", "", "کارت گرافیک مبتنی بر NVIDIA ایسوس مدل Dual GeForce RTX 4060 OC Edition 8GB")
	b := Key("graphics", "", "", "کارت گرافیک ایسوس مدل Dual RTX 4060 OC 8GB")
	if a == "" || a != b {
		t.Fatalf("%q vs %q", a, b)
	}
}

func TestKeyReadsPersianSizes(t *testing.T) {
	one := Key("storage", "", "", "اس اس دی اینترنال ادلینک مدل SSD addlink S85 PCIe Gen4 NVMe ظرفیت یک ترابایت")
	two := Key("storage", "", "", "اس اس دی اینترنال ادلینک مدل SSD addlink S85 PCIe Gen4 NVMe ظرفیت دو ترابایت")
	digits := Key("storage", "", "", "اس اس دی اینترنال ادلینک مدل SSD addlink S85 PCIe Gen4 NVMe ظرفیت ۲ ترابایت")
	if one == "" || two == "" || one == two || two != digits {
		t.Fatalf("1TB %q, 2TB %q, ۲TB %q", one, two, digits)
	}
	// A size it cannot read gives no key at all.
	if k := Key("storage", "", "", "اس اس دی ادلینک مدل S85 PCIe Gen4 NVMe ظرفیت چندین ترابایت"); k != "" {
		t.Fatalf("unread size gave %q", k)
	}
}

func TestSameTitle(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		// Both shops' titles on 2026-12-13; no number, so no Key.
		{"کیس کامپیوتر گرین مدل Hiwa Plus", "کیس کامپیوتر گرین مدل Hiwa Plus", true},
		{"کیس كامپيوتر گرین مدل HIWA PLUS", "کیس گرین Hiwa  Plus", true},
		{"کیس کامپیوتر گرین مدل Hiwa Plus", "کیس کامپیوتر گرین مدل HIWA", false},
		{"کیس کامپیوتر گرین", "کیس کامپیوتر گرین", false}, // names no model
		{"منبع تغذیه کامپیوتر تسکو مدل TP 570N", "منبع تغذیه کامپیوتر 230 وات تسکو مدل TP 570N", false},
		{"رم ۱۶ گیگابایت کینگستون FURY", "رم 16 گیگابایت کینگستون Fury", true},
		{"رم 8 گیگابایت کینگستون FURY", "رم 16 گیگابایت کینگستون Fury", false},
	} {
		if got := SameTitle(tc.a, tc.b); got != tc.want {
			t.Errorf("%q, %q: %v", tc.a, tc.b, got)
		}
	}
}

// Production, 2026-12-13: one case, written differently by each shop.
func TestSameTitleWhereverTheCodeIsSplit(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"کیس کامپیوتر اوست مدل AQ-15TG-B", "کیس کامپیوتر گیمینگ اوست مدل AQ15 TG B", true},
		{"کیس کامپیوتر گیمینگ اوست مدل  AQ5_TG ", "کیس کامپیوتر اوست مدل AQ5-TG", true},
		{"  کیس گیمینگ اوستAQ8B", "کیس اوست مدل AQ-8 B", true},
		{"کیس کامپیوتر اوست مدل AQ-15TG-B", "کیس کامپیوتر اوست مدل AQ-15TG-W", false},
		{"کیس کامپیوتر اوست مدل AQ-15TG-B", "کیس کامپیوتر گیمینگ اوست مدل AQ17TG-B", false},
		{"کیس کامپیوتر اوست مدل GT-AV312", "کیس کامپیوتر اوست مدل GT-AV312-MB", false},
		{"کیس کامپیوتر اوست مدل H5 10", "کیس کامپیوتر اوست مدل H510", false},
		{"کیس اوست مدل AQ15 TG مشکی", "کیس اوست مدل AQ15 TG سفید", true},
		{"کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C", "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C WHITE", true},
		{"کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C", "کیس کامپیوتر گیمینگ ای دیتا ایکس پی جی مدل STARKER AIR BTF", false},
		{"پمپ هوا آکواریوم سوبو مدل AQ-15", "کیس کامپیوتر اوست مدل AQ15", false},
		{"کیس کامپیوتر گرین Green", "کیس کامپیوتر گرین Green", false},
	} {
		if got := SameTitle(tc.a, tc.b); got != tc.want {
			t.Errorf("%q, %q: %v (%q, %q)", tc.a, tc.b, got, TitleKey(tc.a), TitleKey(tc.b))
		}
	}
}

func TestHoldsWordsSplitElsewhere(t *testing.T) {
	a, b := "کیس کامپیوتر اوست مدل AQ-15TG-B", "کیس کامپیوتر گیمینگ اوست مدل AQ15 TG B"
	if !Holds("", a, ModelWords("", b)) || !Holds("", b, ModelWords("", a)) {
		t.Fatal("the same model is not a candidate")
	}
	if Holds("", a, ModelWords("", "کیس اوست مدل AQ17 TG B")) || Holds("", a, nil) {
		t.Fatal("another model is a candidate")
	}
}

// A colour never makes another part, named by both shops or by one.
func TestKeyIgnoresTheColour(t *testing.T) {
	want := Key("case", "", "NZXT H7 Flow", "")
	for _, title := range []string{"NZXT H7 Flow Black", "NZXT H7 Flow White", "NZXT H7 Flow Purple"} {
		if got := Key("case", "", title, ""); want == "" || got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
	if black, white := Key("case", "", "", "کیس ان زد ایکس تی مدل H7 Flow مشکی"), Key("case", "", "", "کیس ان زد ایکس تی مدل H7 Flow سفید"); black == "" || black != white {
		t.Errorf("black %q, white %q", black, white)
	}
}

// WD names its drive lines by colour: they are different drives.
func TestDriveLinesAreNotColours(t *testing.T) {
	blue, green := "WD Blue SATA SSD 1TB", "WD Green SATA SSD 1TB"
	if a, b := Key("storage", "", blue, ""), Key("storage", "", green, ""); a == "" || a == b {
		t.Errorf("keys %q, %q", a, b)
	}
	fa := "اس اس دی اینترنال وسترن دیجیتال مدل %s SATA ظرفیت 1 ترابایت"
	if SameTitle(strings.Replace(fa, "%s", "BLUE", 1), strings.Replace(fa, "%s", "GREEN", 1)) {
		t.Error("two drive lines have the same title")
	}
}

func TestColourWords(t *testing.T) {
	for title, want := range map[string]string{
		"کیس کامپیوتر گرین مدل Hiwa Plus":                      "",
		"Green Hiwa Plus Case Black":                           "black",
		"کیس ان زد ایکس تی H7 Flow سفید":                       "سفید",
		"هارد اینترنال وسترن دیجیتال مدل Blue ظرفیت 1 ترابایت": "",
		"منبع تغذیه کامپیوتر گرین مدل GP650B 80 Plus White":    "",
		"Corsair RM850e 80 Plus Gold Power Supply White":       "white",
		"خنک کننده آبی پردازنده دیپ کول مدل LS720":             "",
		"Lian Li O11 Dynamic Black/White":                      "black+white",
	} {
		if got := strings.Join(slices.Sorted(maps.Keys(colourWords(title))), "+"); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

func TestPersianColoursAreIgnored(t *testing.T) {
	plain := "کیس ان زد ایکس تی مدل H7 Flow"
	for _, word := range []string{"مشکی", "مشكي", "مشکی‌رنگ", "سیاه", "رنگ سفید", "سفيد", "سفیدرنگ", "نقره‌ای", "نقره ای", "طوسی", "آبی",
		"سرمه‌ای", "قرمز", "نارنجی", "زرد", "بنفش", "قهوه‌ای", "کرم", "صورتی"} {
		for _, title := range []string{plain + " " + word, plain + word, plain + " (" + word + ")"} {
			if !SameTitle(plain, title) {
				t.Errorf("%q: %q, want %q", title, TitleKey(title), TitleKey(plain))
			}
		}
	}
}

// Digikala and Technolife write NZXT as "ان زی ایکس تی" (2026-12-18).
func TestShopsSpellingOfNZXTNamesTheMaker(t *testing.T) {
	title := Title{Fa: "کیس کامپیوتر گیمینگ ان زی ایکس تی مدل H9 Flow"}
	if !Sure(builder.Case, title) {
		t.Fatal("not sure of an NZXT case")
	}
	if got, want := Key("case", "", "", title.Fa), Key("case", "", "NZXT H9 Flow", ""); got != want {
		t.Fatalf("key %q, want %q", got, want)
	}
}
