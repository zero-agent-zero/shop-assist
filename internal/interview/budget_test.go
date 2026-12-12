package interview

import (
	"context"
	"errors"
	"slices"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

func priced(prices ...int64) []candidate {
	out := make([]candidate, len(prices))
	for i, p := range prices {
		out[i] = candidate{product: shop.Listing{PriceTomans: &p}}
	}
	return out
}

func linesOf(list []candidate) []int64 {
	var out []int64
	for _, c := range list {
		out = append(out, c.line())
	}
	return out
}

func TestTargetsStartFromLivePrices(t *testing.T) {
	needs := Needs{BudgetTomans: 200, Parts: map[builder.Category]PartNeed{builder.Memory: {Share: .1}, builder.Graphics: {Share: .4}}}
	got, lists := priceTargets(needs, map[builder.Category][]candidate{
		builder.Memory:   priced(53, 60),
		builder.Graphics: priced(34, 93, 99, 114, 120, 156, 193, 239),
	})
	// 200 - (53+34) = 113 spare, a fifth of it to memory.
	if m, g := targetTomans(got, builder.Memory), targetTomans(got, builder.Graphics); m < 74 || m > 76 || g < 123 || g > 125 {
		t.Fatalf("targets %d, %d", m, g)
	}
	if needs.Parts[builder.Graphics].Share != .4 {
		t.Fatal("the caller's needs changed")
	}
	// 34+113 = 147 is reachable; the next step above it stays, the dearest do not.
	g := linesOf(lists[builder.Graphics])
	if len(g) != maxPerSource || g[0] != 34 || g[len(g)-1] != 156 || !slices.Contains(g, int64(120)) {
		t.Fatalf("spread %v", g)
	}
}

func TestDisplayCardsDropped(t *testing.T) {
	list := priced(1, 2)
	list[0].product.Title, list[1].product.Title = "کارت گرافیک ایسوس مدل GT710-SL-2GD5", "کارت گرافیک ایسوس GTX 1650"
	if got := withoutDisplayOnly(list); len(got) != 1 || got[0].line() != 2 {
		t.Fatalf("%v", linesOf(got))
	}
}

func TestShortBudgetStopsBeforeThePick(t *testing.T) {
	r, _ := sizedRig(t)
	needs, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 10_000_000})
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.suggester().Suggest(context.Background(), needs, "fa", func() bool { return true })
	var short *BudgetShortError
	if !errors.As(err, &short) || short.MinTomans <= needs.BudgetTomans {
		t.Fatalf("got %v", err)
	}
}

// storedSpecs previews each fixture part's specs, as stored ones would.
type storedSpecs struct {
	*fakeReader
	byID map[int64]builder.Specs
}

func (r storedSpecs) Preview(_ context.Context, ref shop.Ref, _ builder.Category, _ func(context.Context) (shop.ProductSpecs, error)) (specread.Result, error) {
	return specread.Result{Specs: r.byID[refID(ref)], MatchesCategory: true}, nil
}

// noParts stores nothing; having a part store makes Suggest preload specs.
type noParts struct{}

func (noParts) ObserveProducts(context.Context, builder.Category, string, []shop.Listing) error {
	return nil
}

func TestUnpairableCheapCPUDoesNotHideAShortBudget(t *testing.T) {
	least := func(parts []fixturePart) int64 {
		t.Helper()
		r := newRig(parts)
		s := r.suggester()
		s.o.Parts = noParts{}
		specs := map[int64]builder.Specs{}
		for _, p := range parts {
			specs[refID(r.prices.products[dkID(p.part.ID)].Ref)] = p.part.Specs
		}
		s.o.Reader = storedSpecs{r.reader, specs}
		_, err := s.Suggest(context.Background(), needsFor(t, 10_000_000, true), "fa", func() bool { return true })
		var short *BudgetShortError
		if !errors.As(err, &short) {
			t.Fatalf("got %v", err)
		}
		return short.MinTomans
	}
	old := fp("cpu-old", builder.CPU, builder.Specs{Socket: "LGA1151", PowerWatts: 35}, 1_000_000)
	if with, without := least(append(baseParts(), old)), least(baseParts()); with < without {
		t.Fatalf("an unpairable CPU lowered the minimum: %d < %d", with, without)
	}
}
