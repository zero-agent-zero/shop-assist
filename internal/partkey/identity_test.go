package partkey

import (
	"testing"

	"shop-assist/internal/builder"
)

// Titles of one product in two shops that the word-for-word comparison missed.
func TestIdentityWordsFindTheOtherShopsTitle(t *testing.T) {
	cases := []struct {
		category builder.Category
		a, b     string
		same     bool
	}{
		{builder.Storage, "اس اس دی اینترنال PCIe Gen4 x4 لکسار مدل NQ780 ظرفیت 1 ترابایت", "هارد اس اس دی اینترنال لکسار مدل NQ780 M.2 2280 ظرفیت 1 ترابایت", true},
		{builder.Storage, "اس اس دی اینترنال PCIe Gen4 x4 لکسار مدل NQ780 ظرفیت 1 ترابایت", "هارد اس اس دی اینترنال لکسار مدل NQ780 M.2 2280 ظرفیت 2 ترابایت", false},
		{builder.CPU, "پردازنده اینتل مدل Core i5 12400 Alder Lake Tray", "پردازنده مرکزی اینتل مدل Core i5 12400-Tray", true},
		{builder.CPU, "پردازنده اینتل مدل Core i5 12400 Tray", "پردازنده مرکزی اینتل مدل Core i5 12500-Tray", false},
		{builder.Power, "منبع تغذیه کامپیوتر گیگابایت مدل P550SS ICE 550W 80 PLUS Silver", "منبع تغذیه کامپیوتر گیگابایت مدل P550SS ICE", true},
	}
	for _, c := range cases {
		if got := Holds("", c.b, IdentityWords(c.category, "", c.a)); got != c.same {
			t.Errorf("%q in %q = %v, want %v (%v)", c.a, c.b, got, c.same, IdentityWords(c.category, "", c.a))
		}
	}
	// With nothing but a size left, every word counts: not all 16 GB packs.
	if Holds("", "رم کامپیوتر DDR5 کروشیال ظرفیت 16 گیگابایت", IdentityWords(builder.Memory, "", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز کروشیال ظرفیت 16 گیگابایت")) {
		t.Error("another memory type is a candidate")
	}
}
