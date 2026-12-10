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

func TestNudgeSharesQuietAndEconomy(t *testing.T) {
	base := normalized(t, Needs{NeedsGraphics: true})
	quiet := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Priorities: []string{PriorityQuiet}}))
	if quiet.Parts[builder.Cooler].Share <= base.Parts[builder.Cooler].Share {
		t.Fatal("quiet did not raise the cooler")
	}
	economy := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Tier: TierEconomy}))
	if economy.Parts[builder.Case].Share >= base.Parts[builder.Case].Share ||
		economy.Parts[builder.Graphics].Share <= base.Parts[builder.Graphics].Share {
		t.Fatal("economy did not move money from case to graphics")
	}
}

func TestNudgeSurvivesNormalize(t *testing.T) {
	m := nudgeShares(normalized(t, Needs{NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PriorityPowerCuts, PriorityUpgrade}}))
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
		{Needs{BudgetTomans: 60_000_000, Tier: TierBalanced, Priorities: []string{PriorityUpgrade, PriorityPowerCuts}}, 59_000_000, []string{"ups", "upgrade_psu"}},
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
	n := normalized(t, Needs{NeedsGraphics: true, Tier: TierPremium, Priorities: []string{PriorityQuiet, PriorityWifi}})
	sys := pickSystem(n, "en")
	for _, want := range []string{"premium", "quiet", "Wi-Fi"} {
		if !strings.Contains(sys, want) {
			t.Errorf("pick prompt missing %q", want)
		}
	}
	plain := pickSystem(normalized(t, Needs{NeedsGraphics: true}), "en")
	if strings.Contains(plain, "premium") || strings.Contains(plain, "Wi-Fi") {
		t.Error("balanced prompt carries preference lines")
	}
}
