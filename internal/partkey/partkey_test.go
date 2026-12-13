package partkey

import (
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

func TestKeyDropsNoiseAndColour(t *testing.T) {
	a := Key("memory", "Kingston", "Kingston Fury Beast 16GB DDR5 5600MHz RAM Black", "")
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
