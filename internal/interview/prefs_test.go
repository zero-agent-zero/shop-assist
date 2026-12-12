package interview

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func normalized(t *testing.T, n Needs) Needs {
	t.Helper()
	if n.BudgetTomans == 0 {
		n.BudgetTomans = 60_000_000
	}
	out, err := n.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func shareSum(n Needs) float64 {
	var sum float64
	for _, p := range n.Parts {
		sum += p.Share
	}
	return sum
}

func TestNudgeSharesPremium(t *testing.T) {
	base := normalized(t, Needs{NeedsGraphics: true})
	got := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Tier: TierPremium}))
	if got.Parts[builder.Power].Share <= base.Parts[builder.Power].Share ||
		got.Parts[builder.Motherboard].Share <= base.Parts[builder.Motherboard].Share {
		t.Fatalf("premium did not raise power/motherboard: %+v", got.Parts)
	}
	if math.Abs(shareSum(got)-1) > 1e-9 {
		t.Fatalf("sum %v", shareSum(got))
	}
}

func TestNudgeSharesBalancedNoop(t *testing.T) {
	base := normalized(t, Needs{NeedsGraphics: true})
	got := nudgeShares(base)
	for c, p := range base.Parts {
		if math.Abs(got.Parts[c].Share-p.Share) > 1e-9 {
			t.Fatalf("%s changed: %v → %v", c, p.Share, got.Parts[c].Share)
		}
	}
}

func TestNudgeSharesUpgradeAndEconomy(t *testing.T) {
	base := normalized(t, Needs{NeedsGraphics: true})
	upgrade := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Priorities: []string{PriorityUpgrade}}))
	if upgrade.Parts[builder.Power].Share <= base.Parts[builder.Power].Share {
		t.Fatal("upgrade did not raise the power supply")
	}
	economy := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Tier: TierEconomy}))
	if economy.Parts[builder.Case].Share >= base.Parts[builder.Case].Share ||
		economy.Parts[builder.Graphics].Share <= base.Parts[builder.Graphics].Share {
		t.Fatal("economy did not move money from case to graphics")
	}
}

func TestNudgeSurvivesNormalize(t *testing.T) {
	m := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PriorityRGB, PriorityUpgrade}}))
	again, err := m.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	for c, p := range m.Parts {
		if math.Abs(again.Parts[c].Share-p.Share) > 1e-9 {
			t.Fatalf("%s: %v → %v", c, p.Share, again.Parts[c].Share)
		}
	}
}

func TestTips(t *testing.T) {
	cases := []struct {
		needs Needs
		total int64
		want  []string
	}{
		{Needs{BudgetTomans: 60_000_000, Tier: TierBalanced, Priorities: []string{PriorityUpgrade, "power_cuts"}}, 59_000_000, []string{"upgrade_psu"}},
		{Needs{BudgetTomans: 60_000_000, Tier: TierEconomy, Priorities: []string{}}, 50_000_000, []string{"left_over"}},
		{Needs{BudgetTomans: 60_000_000, Tier: TierEconomy, Priorities: []string{}}, 58_000_000, []string{}},
		{Needs{BudgetTomans: 60_000_000, Tier: TierBalanced}, 40_000_000, []string{}},
	}
	for i, c := range cases {
		if got := tips(c.needs, c.total); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d: got %v want %v", i, got, c.want)
		}
	}
}

func TestPickSystemCarriesPreferences(t *testing.T) {
	n := normalized(t, Needs{NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PrioritySmall, PriorityWifi}})
	sys := pickSystem(n, "en")
	for _, want := range []string{"premium", "compact", "Wi-Fi"} {
		if !strings.Contains(sys, want) {
			t.Errorf("pick prompt missing %q", want)
		}
	}
	plain := pickSystem(normalized(t, Needs{NeedsGraphics: true}), "en")
	if strings.Contains(plain, "premium") || strings.Contains(plain, "Wi-Fi") {
		t.Error("balanced prompt carries preference lines")
	}
}

func TestMatchesBrand(t *testing.T) {
	cases := []struct {
		c     builder.Category
		brand string
		text  string
		want  bool
	}{
		{builder.CPU, "amd", "AMD Ryzen 7 7700 Processor", true},
		{builder.CPU, "intel", "AMD Ryzen 7 7700 Processor", false},
		{builder.CPU, "amd", "پردازنده ای ام دی مدل Ryzen 7 7700", true},
		{builder.CPU, "intel", "پردازنده اینتل مدل Core i5-14400F", true},
		{builder.CPU, "intel", "Intel Core Ultra 5 245K", true},
		{builder.Graphics, "nvidia", "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060", true},
		{builder.Graphics, "amd", "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060", false},
		{builder.Graphics, "amd", "Sapphire Radeon RX 7600 8GB", true},
		{builder.Graphics, "intel", "ASRock Intel Arc B580 Steel Legend", true},
		{builder.Graphics, "nvidia", "Sapphire Radeon RX 7600 8GB", false},
		{builder.CPU, "", "anything", true},
	}
	for _, c := range cases {
		if got := matchesBrand(c.c, c.brand, c.text); got != c.want {
			t.Errorf("%s %s %q: got %v", c.c, c.brand, c.text, got)
		}
	}
}

func TestBrandQuery(t *testing.T) {
	if got := brandQuery(builder.CPU, "پردازنده", "intel"); got != "پردازنده اینتل" {
		t.Errorf("got %q", got)
	}
	if got := brandQuery(builder.Graphics, "کارت گرافیک RTX 4060", "nvidia"); got != "کارت گرافیک RTX 4060" {
		t.Errorf("got %q", got)
	}
	if got := brandQuery(builder.CPU, "پردازنده", ""); got != "پردازنده" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("ق", 78)
	if got := brandQuery(builder.CPU, long, "amd"); got != long {
		t.Errorf("overlong query changed: %q", got)
	}
}

func TestExcludedBrands(t *testing.T) {
	n, err := Needs{BudgetTomans: 50_000_000, BoardBrand: "asus", ExcludedBrands: map[string][]string{
		groupBoard:  {"msi"},
		groupMemory: {"kingston", "corsair", "kingston", "nope"},
		groupHDD:    {"wd"},
	}}.Normalize()
	if err != nil {
		t.Fatal(err)
	}
	// A wanted brand wins, unknown ids and parts the build lacks are dropped.
	want := map[string][]string{groupMemory: {"corsair", "kingston"}}
	if !reflect.DeepEqual(n.ExcludedBrands, want) {
		t.Fatalf("excluded = %v, want %v", n.ExcludedBrands, want)
	}
	if matchesSlot(n, builder.Memory, "رم کینگستون 16 گیگابایت") {
		t.Error("excluded brand matched")
	}
	if !matchesSlot(n, builder.Memory, "رم ADATA XPG 16 گیگابایت") {
		t.Error("allowed brand did not match")
	}
}
