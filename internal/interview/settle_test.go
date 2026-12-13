package interview

import (
	"context"
	"errors"
	"slices"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// joinedParts is a part store that knows other shops' offers of a part.
type joinedParts struct {
	offers    map[shop.Ref][]builder.Offer
	refreshed []shop.Listing
}

func (*joinedParts) ObserveProducts(context.Context, builder.Category, string, []shop.Listing) error {
	return nil
}

func (p *joinedParts) PartOffers(_ context.Context, ref shop.Ref) ([]builder.Offer, error) {
	return p.offers[ref], nil
}

func (p *joinedParts) RefreshKnownProducts(_ context.Context, l []shop.Listing) error {
	p.refreshed = append(p.refreshed, l...)
	return nil
}

// livePrices is fakePrices with live single listings.
type livePrices struct {
	*fakePrices
	live map[shop.Ref]shop.Listing
}

func (p livePrices) Listing(_ context.Context, ref shop.Ref) (shop.Listing, error) {
	if l, ok := p.live[ref]; ok {
		return l, nil
	}
	return shop.Listing{}, shop.ErrNotFound
}

// Production, 2026-12-13: the TSCO TP 570N was sold by Digikala for 6,570,300
// and by Technolife for 5,200,000, but Technolife's search for "power supply"
// did not list it, so the build bought it at Digikala.
func TestSuggestBuysAtTheCheaperShopItsSearchDidNotList(t *testing.T) {
	for _, tc := range []struct {
		name     string
		live     int64
		inStock  bool
		wantShop string
	}{
		{"cheaper", 3_000_000, true, "technolife"},
		{"dearer now", 4_500_000, true, "digikala"},
		{"sold out now", 3_000_000, false, "digikala"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(baseParts())
			r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
			dkPSU, other := dkRef(dkID("psu-650")), shop.Ref{Shop: "technolife", ID: "77"}
			stale := int64(3_500_000)
			parts := &joinedParts{offers: map[shop.Ref][]builder.Offer{dkPSU: {
				{Shop: "technolife", ListingID: "77", Title: "psu-650", URL: "https://tl/77", PriceTomans: &stale, InStock: true},
				{Shop: "digikala", ListingID: dkPSU.ID},
			}}}
			r.reader.results[77] = r.reader.results[dkID("psu-650")]
			s := r.suggester()
			s.o.Parts = parts
			s.o.Shops = livePrices{r.prices, map[shop.Ref]shop.Listing{other: {Ref: other, PriceTomans: &tc.live, InStock: tc.inStock}}}
			res, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow)
			if err != nil {
				t.Fatal(err)
			}
			psu := selectionFor(res, builder.Power)
			if psu.Offer.Shop != tc.wantShop {
				t.Fatalf("bought at %s for %d", psu.Offer.Shop, *psu.Offer.PriceTomans)
			}
			if tc.wantShop == "technolife" {
				if *psu.PriceTomans != tc.live || psu.Offer.URL != "https://tl/77" || psu.Specs.Wattage != 650 {
					t.Fatalf("psu %+v offer %+v", psu, psu.Offer)
				}
				if others := res.OtherOffers["technolife:77"]; len(others) != 1 || others[0].Shop != "digikala" {
					t.Fatalf("other offers %+v", res.OtherOffers)
				}
			}
			if want := tc.inStock; (len(parts.refreshed) == 1) != want {
				t.Fatalf("refreshed %+v", parts.refreshed)
			}
		})
	}
}

// tightParts can be built within 60M only with parts that do not fit: the
// cheap CPU is AM4 beside AM5 boards.
func tightParts() []fixturePart {
	parts := slices.DeleteFunc(baseParts(), func(p fixturePart) bool { return p.part.Category == builder.CPU })
	return append(parts,
		fp("cpu-5600", builder.CPU, builder.Specs{Socket: "AM4", PowerWatts: 76, IntegratedGraphics: no()}, 6_000_000),
		fp("cpu-9950", builder.CPU, builder.Specs{Socket: "AM5", PowerWatts: 170, IntegratedGraphics: yes()}, 50_000_000))
}

// An AI that keeps to the budget at any cost picks the CPU that does not fit.
func misfitAgent() agentChatFunc {
	return func(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error) {
		return llm.Reply{Content: pickReply(with(goodPicks, "cpu", dk("cpu-5600")), nil)}, nil
	}
}

func TestOverBudgetNeverGivesAMisfit(t *testing.T) {
	for _, agent := range []bool{true, false} {
		for _, accept := range []bool{false, true} {
			r := newRig(tightParts())
			r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks, "cpu", dk("cpu-5600")), nil)}
			s := r.suggester()
			if agent {
				s.o.Agent = misfitAgent()
			}
			needs := needsFor(t, 60_000_000, true)
			needs.AcceptOver = accept
			res, err := s.Suggest(context.Background(), needs, "en", r.allow)
			if !accept {
				var short *BudgetShortError
				if !errors.As(err, &short) || short.MinTomans <= 60_000_000 {
					t.Fatalf("agent %v: err %v, result %+v", agent, err, res.Failures)
				}
				continue
			}
			if err != nil {
				t.Fatalf("agent %v: %v", agent, err)
			}
			if !slices.Equal(res.Failures, []string{"budget"}) || selectionFor(res, builder.CPU).Specs.Socket != "AM5" || res.ShortTomans <= 0 {
				t.Fatalf("agent %v: failures %v total %d", agent, res.Failures, res.TotalTomans)
			}
		}
	}
}

func TestNothingFitsIsNoCompatible(t *testing.T) {
	parts := slices.DeleteFunc(tightParts(), func(p fixturePart) bool { return p.part.ID == "cpu-9950" })
	r := newRig(parts)
	s := r.suggester()
	s.o.Agent = misfitAgent()
	if _, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow); !errors.Is(err, ErrNoCompatible) {
		t.Fatalf("err %v", err)
	}
}

// Fitting parts over budget beat misfits within it; before, one failure each
// was a tie and the later attempt won.
func TestBetterAttemptPutsFitBeforeBudget(t *testing.T) {
	over, misfit := &attempt{failures: []string{"budget"}}, &attempt{failures: []string{builder.RuleCPUSocket}}
	if betterAgentAttempt(over, misfit) != over || betterAgentAttempt(misfit, over) != over {
		t.Fatal("a misfit won")
	}
}

// The cheapest build counts the power supply its graphics card needs.
func TestCheapestFittingCoversPower(t *testing.T) {
	r := &run{reads: map[readKey]specRead{}, needs: Needs{NeedsGraphics: true}, cands: map[builder.Category][]candidate{
		builder.CPU:      {fitCandidate("cpu", builder.CPU, 10, 0, builder.Specs{PowerWatts: 100})},
		builder.Graphics: {fitCandidate("gpu", builder.Graphics, 20, 0, builder.Specs{PowerWatts: 300})},
		builder.Power: {fitCandidate("300W", builder.Power, 1, 0, builder.Specs{Wattage: 300}),
			fitCandidate("650W", builder.Power, 5, 0, builder.Specs{Wattage: 650})},
	}}
	for _, list := range r.cands {
		for _, c := range list {
			read := specRead{known: true}
			read.result.MatchesCategory, read.result.Specs = true, c.specs
			r.remember(c, read)
		}
	}
	if got, parts := r.cheapestFitting(); got != 35 || len(parts) != 3 {
		t.Fatalf("got %d with %d parts", got, len(parts))
	}
}

// Production, 2026-12-13: the Green Hiwa Plus case was shown at one shop only
// because nobody had looked it up in the other one yet.
func TestSuggestComparesAPartSeenForTheFirstTime(t *testing.T) {
	r := newRig(baseParts())
	dkCase, other, price := dkRef(dkID("case-a")), shop.Ref{Shop: "technolife", ID: "77660"}, int64(1_700_000)
	parts := &joinedParts{offers: map[shop.Ref][]builder.Offer{}}
	compared := 0
	s := r.suggester()
	s.o.Parts = parts
	s.o.Shops = livePrices{r.prices, map[shop.Ref]shop.Listing{other: {Ref: other, Title: "case-a", PriceTomans: &price, InStock: true}}}
	s.o.Fill = &fakeFill{compare: func(m map[builder.Category][]shop.Listing) {
		for _, list := range m {
			compared += len(list)
		}
		// The lookup by title finds it in the other shop and joins the two.
		parts.offers[dkCase] = []builder.Offer{{Shop: "technolife", ListingID: "77660", Title: "case-a"}}
	}}
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	res, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow)
	if err != nil {
		t.Fatal(err)
	}
	box := selectionFor(res, builder.Case)
	if box.Offer.Shop != "technolife" || *box.PriceTomans != price || len(box.Specs.FormFactors) == 0 {
		t.Fatalf("case %+v offer %+v", box, box.Offer)
	}
	if others := res.OtherOffers[other.String()]; len(others) != 1 || others[0].Shop != "digikala" {
		t.Fatalf("other offers %+v", res.OtherOffers)
	}
	var total int64
	for _, sel := range res.Selections {
		total += lineOf(sel)
	}
	if total != res.TotalTomans || compared != 8 || !res.Passing {
		t.Fatalf("total %d of %d, compared %d, failures %v", res.TotalTomans, total, compared, res.Failures)
	}
}
