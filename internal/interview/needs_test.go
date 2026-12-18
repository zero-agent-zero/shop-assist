package interview

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func TestNormalizeNeeds(t *testing.T) {
	if _, err := (Needs{}).Normalize(); !errors.Is(err, ErrBudgetNeeded) {
		t.Fatalf("zero budget: %v", err)
	}
	if _, err := (Needs{BudgetTomans: 1_000_000_000_000_000}).Normalize(); !errors.Is(err, ErrBudgetNeeded) {
		t.Fatalf("huge budget: %v", err)
	}
	n, err := Needs{BudgetTomans: 50_000_000, NeedsGraphics: true, Parts: map[builder.Category]PartNeed{
		builder.CPU:      {Share: 5, Query: strings.Repeat("q", 81), Want: strings.Repeat("w", 200)},
		builder.Graphics: {Share: -1, Query: " rtx "},
		"bogus":          {Query: "x"},
	}}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if n.Parts[builder.Cooler].Query != defaultQueries[builder.Cooler] || len(n.Parts) != 8 {
		t.Fatalf("defaults: %+v", n.Parts)
	}
	if n.Parts[builder.CPU].Query != defaultQueries[builder.CPU] || len([]rune(n.Parts[builder.CPU].Want)) != 160 || n.Parts[builder.Graphics].Query != "rtx" {
		t.Fatalf("text: %+v", n.Parts)
	}
	var sum float64
	for _, p := range n.Parts {
		if p.Share <= 0 || p.Share > 1 {
			t.Fatalf("share %v", p.Share)
		}
		sum += p.Share
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("sum %v", sum)
	}
	n, _ = Needs{BudgetTomans: 50_000_000, Parts: map[builder.Category]PartNeed{builder.Graphics: {Query: "x"}}}.Normalize()
	if _, has := n.Parts[builder.Graphics]; has || len(n.Parts) != 7 {
		t.Fatal("graphics not dropped")
	}
}

func TestNormalizeIdempotentAndDefaults(t *testing.T) {
	in := Needs{BudgetTomans: 50_000_000, Parts: map[builder.Category]PartNeed{builder.CPU: {Query: "a\n\t b", Share: 1e-9}}}
	once, err := in.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	twice, _ := once.Normalize()
	if !reflect.DeepEqual(once, twice) {
		t.Fatalf("not idempotent: %+v vs %+v", once, twice)
	}
	if once.Parts[builder.CPU].Query != "a b" {
		t.Fatalf("query %q", once.Parts[builder.CPU].Query)
	}
	if math.Abs(once.Parts[builder.CPU].Share-defaultShares[builder.CPU]/(1-defaultShares[builder.Graphics])) > 1e-9 || len(once.Parts) != 7 {
		t.Fatalf("shares %+v", once.Parts)
	}
	var sum float64
	for _, p := range once.Parts {
		sum += p.Share
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("sum %v", sum)
	}
}

func TestNormalizeBudgetBoundaries(t *testing.T) {
	for b, ok := range map[int64]bool{999_999: false, 1_000_000: true, builder.MaxPriceTomans: true, builder.MaxPriceTomans + 1: false} {
		if _, err := (Needs{BudgetTomans: b}).Normalize(); (err == nil) != ok {
			t.Errorf("%d: %v", b, err)
		}
	}
}

func TestNormalizePreferences(t *testing.T) {
	base := func(n Needs) Needs {
		n.BudgetTomans = 50_000_000
		out, err := n.Normalize()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cases := []struct {
		name string
		in   Needs
		tier string
		cpu  string
		gpu  string
	}{
		{"defaults", Needs{}, "balanced", "", ""},
		{"premium spaced", Needs{Tier: " Premium "}, "premium", "", ""},
		{"unknown tier", Needs{Tier: "ultra"}, "balanced", "", ""},
		{"amd upper", Needs{CPUBrand: "AMD"}, "balanced", "amd", ""},
		{"intel persian", Needs{CPUBrand: "اینتل"}, "balanced", "intel", ""},
		{"unknown cpu", Needs{CPUBrand: "via"}, "balanced", "", ""},
		{"gpu without graphics", Needs{GPUBrand: "Nvidia"}, "balanced", "", ""},
		{"gpu with graphics", Needs{GPUBrand: "Nvidia", NeedsGraphics: true}, "balanced", "", "nvidia"},
		{"nvidia is not a cpu", Needs{CPUBrand: "nvidia"}, "balanced", "", ""},
	}
	for _, c := range cases {
		n := base(c.in)
		if n.Tier != c.tier || n.CPUBrand != c.cpu || n.GPUBrand != c.gpu {
			t.Errorf("%s: got tier=%q cpu=%q gpu=%q", c.name, n.Tier, n.CPUBrand, n.GPUBrand)
		}
		if n.Priorities == nil {
			t.Errorf("%s: nil priorities", c.name)
		}
	}
	n := base(Needs{Priorities: []string{"x", "quiet", "RGB", "power_cuts", "rgb"}})
	if !reflect.DeepEqual(n.Priorities, []string{"rgb"}) {
		t.Fatalf("priorities %v", n.Priorities)
	}
	n = base(Needs{Priorities: []string{"wifi", "upgrade"}})
	if !reflect.DeepEqual(n.Priorities, []string{"upgrade", "wifi"}) {
		t.Fatalf("priorities not canonical order: %v", n.Priorities)
	}
}

func TestNormalizePreferencesIdempotent(t *testing.T) {
	in := Needs{BudgetTomans: 50_000_000, NeedsGraphics: true, Tier: "Economy", CPUBrand: "ای ام دی", GPUBrand: "انویدیا",
		Priorities: []string{"rgb", "upgrade", "rgb"}}
	once, err := in.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	twice, _ := once.Normalize()
	if once.Tier != twice.Tier || once.CPUBrand != twice.CPUBrand || once.GPUBrand != twice.GPUBrand ||
		!reflect.DeepEqual(once.Priorities, twice.Priorities) {
		t.Fatalf("not idempotent: %+v vs %+v", once, twice)
	}
	if once.Tier != "economy" || once.CPUBrand != "amd" || once.GPUBrand != "nvidia" || !reflect.DeepEqual(once.Priorities, []string{"upgrade", "rgb"}) {
		t.Fatalf("got %+v", once)
	}
}
