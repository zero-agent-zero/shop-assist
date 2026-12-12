package interview

import (
	"context"
	"errors"
	"testing"
)

func TestUncheckedResultsAreNotAMissingBrand(t *testing.T) {
	r, _ := sizedRig(t)
	s := r.suggester()
	s.o.Check = uncheckedAll{}
	needs, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 80_000_000, BoardBrand: "asus"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.candidates(context.Background(), needs); !errors.Is(err, ErrAISlow) {
		t.Fatalf("got %v", err)
	}
}
