package interview

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"shop-assist/internal/builder"
)

func TestNeedsFromProfiles(t *testing.T) {
	cases := []struct {
		use, detail string
		graphics    bool
	}{
		{"office", "", false},
		{"work", "photo", false},
		{"gaming", "4k", true},
		{"gaming", "", true},
		{"work", "ai", true},
		{"work", "", true},
		{"mixed", "", true},
	}
	for _, c := range cases {
		n, err := NeedsFrom(Answers{Use: c.use, Detail: c.detail, BudgetTomans: 80_000_000})
		if err != nil {
			t.Fatalf("%s/%s: %v", c.use, c.detail, err)
		}
		if n.NeedsGraphics != c.graphics {
			t.Fatalf("%s/%s: graphics %v", c.use, c.detail, n.NeedsGraphics)
		}
		if _, ok := n.Parts[builder.Graphics]; ok != c.graphics {
			t.Fatalf("%s/%s: graphics part present=%v", c.use, c.detail, ok)
		}
		if math.Abs(shareSum(n)-1) > 1e-9 {
			t.Fatalf("%s/%s: sum %v", c.use, c.detail, shareSum(n))
		}
		for cat, p := range n.Parts {
			if p.Want == "" {
				t.Fatalf("%s/%s: %s has no want", c.use, c.detail, cat)
			}
		}
	}
	g, _ := NeedsFrom(Answers{Use: "gaming", Detail: "4k", BudgetTomans: 80_000_000})
	if g.Parts[builder.Graphics].Share <= g.Parts[builder.CPU].Share {
		t.Fatal("gaming 4k: graphics should outweigh cpu")
	}
	ai, _ := NeedsFrom(Answers{Use: "work", Detail: "ai", BudgetTomans: 80_000_000})
	for c, p := range ai.Parts {
		if c != builder.Graphics && p.Share >= ai.Parts[builder.Graphics].Share {
			t.Fatalf("work ai: %s share %v ≥ graphics", c, p.Share)
		}
	}
}

func TestNeedsFromRejects(t *testing.T) {
	if _, err := NeedsFrom(Answers{Use: "x", BudgetTomans: 80_000_000}); !errors.Is(err, ErrInvalidAnswers) {
		t.Fatalf("unknown use: %v", err)
	}
	if _, err := NeedsFrom(Answers{Use: "office", Detail: "4k", BudgetTomans: 80_000_000}); !errors.Is(err, ErrInvalidAnswers) {
		t.Fatalf("office 4k: %v", err)
	}
	if _, err := NeedsFrom(Answers{Use: "gaming", Detail: "photo", BudgetTomans: 80_000_000}); !errors.Is(err, ErrInvalidAnswers) {
		t.Fatalf("gaming photo: %v", err)
	}
	if _, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p"}); !errors.Is(err, ErrBudgetNeeded) {
		t.Fatalf("budget 0: %v", err)
	}
}

func TestNeedsFromNote(t *testing.T) {
	n, err := NeedsFrom(Answers{Use: "work", Detail: "video", BudgetTomans: 80_000_000, Note: "  needs Premiere "})
	if err != nil {
		t.Fatal(err)
	}
	if n.Note != "needs Premiere" || n.Summary != "work video" {
		t.Fatalf("summary %q note %q", n.Summary, n.Note)
	}
	if _, err := NeedsFrom(Answers{Use: "office", BudgetTomans: 80_000_000, Note: strings.Repeat("ن", 400)}); err != nil {
		t.Fatalf("long note: %v", err)
	}
}

func TestNeedsFromKeepsPreferences(t *testing.T) {
	n, err := NeedsFrom(Answers{Use: "gaming", Detail: "1440p", BudgetTomans: 80_000_000,
		Tier: "Premium", CPUBrand: "AMD", GPUBrand: "nvidia", Priorities: []string{"wifi", "quiet", "upgrade", "bogus"}})
	if err != nil {
		t.Fatal(err)
	}
	if n.Tier != TierPremium || n.CPUBrand != "amd" || n.GPUBrand != "nvidia" ||
		!reflect.DeepEqual(n.Priorities, []string{PriorityUpgrade, PriorityWifi}) {
		t.Fatalf("%+v", n)
	}
	o, _ := NeedsFrom(Answers{Use: "office", BudgetTomans: 80_000_000, GPUBrand: "nvidia"})
	if o.GPUBrand != "" {
		t.Fatal("office kept a GPU brand")
	}
}

// The whole note (up to 300 runes) reaches the pick, as its own field.
func TestNeedsFromKeepsWholeNote(t *testing.T) {
	note := strings.Repeat("ن", 299) + "Z"
	n, err := NeedsFrom(Answers{Use: "work", Detail: "video", BudgetTomans: 80_000_000, Note: note + " extra words"})
	if err != nil {
		t.Fatal(err)
	}
	if n.Note != note {
		t.Fatalf("note has %d runes", len([]rune(n.Note)))
	}
	payload := pickPayload(n, nil)
	if !strings.Contains(payload, note) {
		t.Fatal("note not in the pick payload")
	}
}

// Office skips the brands step, so a brand chosen earlier is dropped.
func TestNeedsFromOfficeDropsBrands(t *testing.T) {
	n, err := NeedsFrom(Answers{Use: "office", BudgetTomans: 80_000_000, CPUBrand: "intel", GPUBrand: "nvidia"})
	if err != nil {
		t.Fatal(err)
	}
	if n.CPUBrand != "" || n.GPUBrand != "" {
		t.Fatalf("office kept brands: %q %q", n.CPUBrand, n.GPUBrand)
	}
}
