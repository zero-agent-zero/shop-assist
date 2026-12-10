package interview

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func v(t string) Turn { return Turn{"visitor", t} }
func a(t string) Turn { return Turn{"assistant", t} }

func TestValidateTranscript(t *testing.T) {
	cases := []struct {
		name  string
		turns []Turn
		ok    bool
	}{
		{"single", []Turn{v("hi")}, true},
		{"full", []Turn{v("1"), a("q"), v("2"), a("q"), v("3"), a("q"), v("4")}, true},
		{"five visitors", []Turn{v("1"), a("q"), v("2"), a("q"), v("3"), a("q"), v("4"), a("q"), v("5")}, true},
		{"six visitors", []Turn{v("1"), a("q"), v("2"), a("q"), v("3"), a("q"), v("4"), a("q"), v("5"), a("q"), v("6")}, false},
		{"starts assistant", []Turn{a("q"), v("1")}, false},
		{"two visitors", []Turn{v("1"), v("2")}, false},
		{"ends assistant", []Turn{v("1"), a("q")}, false},
		{"long", []Turn{v(strings.Repeat("ا", 601))}, false},
		{"long ok", []Turn{v(strings.Repeat("ا", 600))}, true},
		{"empty", []Turn{v("  ")}, false},
		{"none", nil, false},
		{"bad role", []Turn{{"system", "x"}}, false},
		{"long assistant", []Turn{v("1"), a(strings.Repeat("x", 301)), v("2")}, false},
	}
	for _, c := range cases {
		err := ValidateTranscript(c.turns)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v", c.name, err)
		}
		if err != nil && !errors.Is(err, ErrInvalidTranscript) {
			t.Errorf("%s: wrong error %v", c.name, err)
		}
	}
}

func TestFinal(t *testing.T) {
	two := []Turn{v("1"), a("q"), v("2"), a("q"), v("3")}
	three := []Turn{v("1"), a("q"), v("2"), a("q"), v("3"), a("q"), v("4")}
	four := []Turn{v("1"), a("q"), v("2"), a("q"), v("3"), a("q"), v("4"), a("q"), v("5")}
	if Final(two, false) || Final(three, false) || !Final(four, false) || !Final(two, true) {
		t.Fatal("Final wrong")
	}
}

func TestChatPromptCarriesLocaleAndFinal(t *testing.T) {
	turns := []Turn{v("gaming"), a("budget?"), v("60m")}
	m := ChatPrompt(turns, "fa", true)
	if !strings.HasPrefix(m[0].Content, "Step: chat\n") || m[0].Role != "system" {
		t.Fatal("bad system message")
	}
	for _, want := range []string{"Reply in Persian", "Do not ask; return needs now"} {
		if !strings.Contains(m[0].Content, want) {
			t.Errorf("missing %q", want)
		}
	}
	if len(m) != 4 || m[1].Role != "user" || m[2].Role != "assistant" || m[3].Content != "60m" {
		t.Fatalf("bad messages %+v", m)
	}
	en := ChatPrompt(turns, "en", false)[0].Content
	if !strings.Contains(en, "Reply in English") || strings.Contains(en, "Do not ask") {
		t.Fatal("bad english non-final prompt")
	}
}

func TestParseChat(t *testing.T) {
	needs := `{"needs":{"budgetTomans":60000000,"summary":"gaming","needsGraphics":true,"parts":{"cpu":{"want":"x","query":"y","share":0.3}}}}`
	r, err := ParseChat("Sure!\n{\"ask\":\"Which games?\"}", false)
	if err != nil || r.Ask != "Which games?" || r.Needs != nil {
		t.Fatalf("ask: %+v %v", r, err)
	}
	r, err = ParseChat("```json\n"+needs+"\n```", false)
	if err != nil || r.Needs == nil || len(r.Needs.Parts) != 8 {
		t.Fatalf("needs: %+v %v", r, err)
	}
	if r, err = ParseChat(`{"ready":true,"needs":`+needs[9:], true); err != nil || r.Needs == nil {
		t.Fatalf("ready: %+v %v", r, err)
	}
	bad := map[string]bool{
		`{"ask":"q"}`:                           true,
		"no json":                               true,
		"{broken":                               false,
		`{"ask":""}`:                            false,
		`{"foo":1}`:                             false,
		`{"needs":{"budgetTomans":"60000000"}}`: true,
		`{"needs":{"budgetTomans":60000000.5}}`: true,
		`{"needs":{"budgetTomans":0}}`:          true,
	}
	for in, final := range bad {
		if _, err := ParseChat(in, final); err == nil && !(in == `{"ask":"q"}` && !final) {
			t.Errorf("%s final=%v: want error", in, final)
		}
	}
	if _, err := ParseChat(`{"ask":"`+strings.Repeat("x", 301)+`"}`, false); err == nil {
		t.Error("long ask accepted")
	}
	// The model sometimes asks as bare text instead of JSON.
	if r, err := ParseChat(" رزولوشن مانیتور را 1080p می‌خواهید یا 1440p؟\n", false); err != nil || r.Ask != "رزولوشن مانیتور را 1080p می‌خواهید یا 1440p؟" {
		t.Errorf("bare ask: %+v %v", r, err)
	}
	for _, in := range []string{"   ", strings.Repeat("x", 301)} {
		if _, err := ParseChat(in, false); err == nil {
			t.Errorf("bare ask %q accepted", in)
		}
	}
}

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

func TestChatPromptTrimsText(t *testing.T) {
	m := ChatPrompt([]Turn{v(strings.Repeat(" ", 100000) + "x" + strings.Repeat("\n", 100000))}, "en", false)
	if m[1].Content != "x" {
		t.Fatalf("not trimmed: %d bytes", len(m[1].Content))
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
	if math.Abs(once.Parts[builder.CPU].Share-0.20/0.64) > 1e-9 || len(once.Parts) != 7 {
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
	n := base(Needs{Priorities: []string{"x", "quiet", "QUIET", "power_cuts"}})
	if !reflect.DeepEqual(n.Priorities, []string{"quiet", "power_cuts"}) {
		t.Fatalf("priorities %v", n.Priorities)
	}
	n = base(Needs{Priorities: []string{"wifi", "quiet"}})
	if !reflect.DeepEqual(n.Priorities, []string{"quiet", "wifi"}) {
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

func TestParseChatOptions(t *testing.T) {
	long := strings.Repeat("x", 41)
	r, err := ParseChat(`{"ask":"Tier?","options":["Economy"," Balanced ","","`+long+`","Balanced","Premium","Extra","Sixth"]}`, false)
	if err != nil || r.Ask != "Tier?" || !reflect.DeepEqual(r.Options, []string{"Economy", "Balanced", "Premium", "Extra"}) {
		t.Fatalf("options: %+v %v", r, err)
	}
	r, err = ParseChat(`{"ask":"q","options":"bad"}`, false)
	if err != nil || r.Options != nil {
		t.Fatalf("bad options: %+v %v", r, err)
	}
	r, err = ParseChat("Which games?", false)
	if err != nil || r.Options != nil {
		t.Fatalf("bare: %+v %v", r, err)
	}
	r, err = ParseChat(`{"ask":"q","options":["`+strings.Repeat("ا", 40)+`"]}`, false)
	if err != nil || len(r.Options) != 1 {
		t.Fatalf("40 runes: %+v %v", r, err)
	}
}

func TestChatPromptMentionsPreferences(t *testing.T) {
	sys := ChatPrompt([]Turn{v("hi")}, "en", false)[0].Content
	for _, want := range []string{`"options"`, `"tier"`, `"cpuBrand"`, `"gpuBrand"`, `"priorities"`, "power_cuts", "economy", "premium"} {
		if !strings.Contains(sys, want) {
			t.Errorf("prompt missing %s", want)
		}
	}
}
