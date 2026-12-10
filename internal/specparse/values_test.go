package specparse

import "testing"

func TestDigits(t *testing.T) {
	for input, want := range map[string]string{
		"۱٬۲۰۰":   "1200",
		"١,٢٠٠":   "1200",
		"1.200 W": "1200 W",
		"1 200 W": "1200 W",
		"3.8":     "3.8",
	} {
		if got := Digits(input); got != want {
			t.Errorf("Digits(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestWatts(t *testing.T) {
	for input, want := range map[string]int{
		"تا ۸۸ وات":    88,
		"1,200 watts":  1200,
		"650W":         650,
		"65,88 W":      0,
		"1,200/1600 W": 0,
		"-650 W":       0,
		"650":          0,
		"650 Wh":       0,
	} {
		if got, ok := Watts(input); got != want || ok != (want > 0) {
			t.Errorf("Watts(%q) = %d, %t, want %d", input, got, ok, want)
		}
	}
}
