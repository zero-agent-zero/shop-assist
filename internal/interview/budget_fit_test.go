package interview

import (
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

func TestMemoryTypeOfTitles(t *testing.T) {
	for _, tc := range []struct {
		title string
		board bool
		want  string
	}{
		{"رم کامپیوتر DDR4 تک کاناله 2666 مگاهرتز CL19 کینگستون", false, "DDR4"},
		{"رم کامپیوتر کینگ‌مکس DDR5 تک کاناله 8 گیگابایت", false, "DDR5"},
		{"مادربرد ایسوس مدل PRIME H610M-K D4", true, "DDR4"},
		{"مادربرد ایسوس مدل PRIME B760M-A WIFI D4-CSM", true, "DDR4"},
		{"مادربرد ایسوس مدل TUF GAMING B760-PLUS WIFI DDR5", true, "DDR5"},
		{"مادربرد ایسوس مدل PRIME H610M-A WIFI", true, ""},
		{"مادربرد گیگابایت مدل H610M H V3 DDR4 (rev. 1.0)", true, "DDR4"},
		{"رم D4 نامشخص", false, ""}, // "D4" is read on boards only
		{"مادربرد ام اس آی مدل PRO B760M-E DDR4 / DDR5", true, ""},
	} {
		if got := memoryTypeOf(tc.title, tc.board); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.title, got, tc.want)
		}
	}
}

func fitCandidate(id string, category builder.Category, price int64, units int, specs builder.Specs) candidate {
	return candidate{id: id, slot: category, category: category, units: units, specs: specs,
		product: shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: id}, Title: id, PriceTomans: &price, InStock: true}}
}

// The run behind the office build of 2026-12-12: every board takes DDR5, the
// cheap memory is DDR4, and the cheap CPUs have no built-in graphics.
func TestMinimumCompatibleSkipsPartsThatCannotGoTogether(t *testing.T) {
	no, yes := false, true
	r := &run{needs: Needs{NeedsGraphics: false}, reads: map[readKey]specRead{}, cands: map[builder.Category][]candidate{
		builder.CPU: {
			fitCandidate("i3-12100F", builder.CPU, 26_690_000, 0, builder.Specs{Socket: "LGA1700", IntegratedGraphics: &no}),
			fitCandidate("i3-12100", builder.CPU, 31_175_800, 0, builder.Specs{Socket: "LGA1700", IntegratedGraphics: &yes}),
		},
		builder.Motherboard: {
			fitCandidate("H610M-K DDR5", builder.Motherboard, 14_844_000, 0, builder.Specs{Socket: "LGA1700", Memory: "DDR5", FormFactor: "MATX"}),
		},
		builder.Memory: {
			fitCandidate("DDR4 8GB", builder.Memory, 12_700_000, 2, builder.Specs{Memory: "DDR4", StickGB: 8, Sticks: 1}),
			fitCandidate("DDR5 8GB", builder.Memory, 34_000_000, 2, builder.Specs{Memory: "DDR5", StickGB: 8, Sticks: 1}),
		},
		builder.Storage: {fitCandidate("SSD", builder.Storage, 13_450_000, 0, builder.Specs{})},
	}}
	// CPU and board specs come from reads; memory types from the titles.
	for _, slot := range []builder.Category{builder.CPU, builder.Motherboard} {
		for _, c := range r.cands[slot] {
			r.remember(c, specRead{result: specread.Result{Specs: c.specs, MatchesCategory: true}, known: true})
		}
	}
	naive := minimumTomans(r.cands)
	got := r.minimumCompatible()
	want := int64(31_175_800 + 14_844_000 + 2*34_000_000 + 13_450_000)
	if got != want {
		t.Fatalf("minimum %d, want %d (cheapest of each alone: %d)", got, want, naive)
	}
	// An unknown memory type counts as fitting: the minimum stays a lower bound.
	r.cands[builder.Memory] = append(r.cands[builder.Memory], fitCandidate("8GB", builder.Memory, 12_000_000, 2, builder.Specs{StickGB: 8, Sticks: 1}))
	if got := r.minimumCompatible(); got != 31_175_800+14_844_000+2*12_000_000+13_450_000 {
		t.Fatalf("with an unknown kit: %d", got)
	}
}

func TestIntelWithoutGraphicsTitles(t *testing.T) {
	for title, want := range map[string]bool{
		"پردازنده اینتل مدل Core i3 12100F Tray":      true,
		"پردازنده مرکزی اینتل مدل Core i5 14600KF":    true,
		"پردازنده مرکزی اینتل مدل Core i3 12100-Tray": false,
		"Intel Core i5 13400 Box":                     false,
		"پردازنده ای ام دی مدل Ryzen 5 7600X":         false,
	} {
		if got := intelWithoutGraphics(title); got != want {
			t.Errorf("%q: %v", title, got)
		}
	}
}

// Parts outside the shortlist count too: here the only DDR4 board is dearer
// than the shortlist's target, and it makes the cheapest build.
func TestMinimumCompatibleLooksBeyondTheShortlist(t *testing.T) {
	ddr5 := fitCandidate("H610M-K DDR5", builder.Motherboard, 14_844_000, 0, builder.Specs{Memory: "DDR5"})
	ddr4 := fitCandidate("H610M-K D4", builder.Motherboard, 23_600_000, 0, builder.Specs{Memory: "DDR4"})
	kit4 := fitCandidate("DDR4 8GB", builder.Memory, 12_700_000, 2, builder.Specs{Memory: "DDR4"})
	kit5 := fitCandidate("DDR5 8GB", builder.Memory, 34_000_000, 2, builder.Specs{Memory: "DDR5"})
	r := &run{reads: map[readKey]specRead{},
		cands: map[builder.Category][]candidate{builder.Motherboard: {ddr5}, builder.Memory: {kit4, kit5}},
		found: map[builder.Category][]candidate{builder.Motherboard: {ddr5, ddr4}, builder.Memory: {kit4, kit5}}}
	if got, want := r.minimumCompatible(), int64(23_600_000+2*12_700_000); got != want {
		t.Fatalf("minimum %d, want %d", got, want)
	}
	// The AI is offered that board too.
	r.widenShortlist()
	if boards := r.cands[builder.Motherboard]; len(boards) != 2 || boards[1].id != "H610M-K D4" {
		t.Fatalf("shortlist boards %+v", boards)
	}
	r.widenShortlist()
	if len(r.cands[builder.Motherboard]) != 2 {
		t.Fatal("added twice")
	}
}
