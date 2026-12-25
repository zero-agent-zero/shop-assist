package appliance

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"shop-assist/internal/shop"
)

func kind(t *testing.T, code string) Kind {
	t.Helper()
	k, ok := Find(code)
	if !ok {
		t.Fatalf("no kind %q", code)
	}
	return k
}

func TestIsRejectsAccessories(t *testing.T) {
	for _, tc := range []struct {
		kind, title string
		want        bool
	}{
		{"refrigerator", "یخچال فریزر 24 فوت دوو مدل BMi-10", true},
		{"refrigerator", "فیلتر تصفیه آب یخچال سامسونگ", false},
		{"refrigerator", "یخچال اسباب بازی مدل 12", false},
		{"washer", "ماشین لباسشویی دوو 8 کیلویی مدل LM-830S", true},
		{"washer", "شلنگ تخلیه ماشین لباسشویی", false},
		{"washer", "مینی ماشین لباسشویی 3 کیلویی مدل M3", true},
		{"tv", "پایه دیواری تلویزیون مدل W3", false},
		{"vacuum", "جارو شارژی بوش مدل BCHF2MX20", true},
		{"vacuum", "پاکت جاروبرقی بوش", false},
		{"microwave", "ماكروويو پاناسونیک مدل NN-ST34", true},
		{"iron", "اتو بخار فیلیپس مدل DST5010", true},
		{"iron", "اتو مو فیلیپس مدل BHS375", false},
		{"iron", "اتوبوس اسباب بازی", false},
		{"teamaker", "چای‌ساز روی هم فیلیپس مدل PHI-DKS760", true},
	} {
		if got := kind(t, tc.kind).Is(tc.title); got != tc.want {
			t.Errorf("%s Is(%q) = %v", tc.kind, tc.title, got)
		}
	}
}

func TestSameModelAcrossShops(t *testing.T) {
	for _, tc := range []struct {
		kind, a, b string
		want       bool
	}{
		{"washer", "ماشین لباسشویی دوو 9 کیلویی مدل LM9120W", "ماشین لباسشویی 9 کیلوگرم اتوماتیک دوو مدل LM-9120W", true},
		{"washer", "ماشین لباسشویی 9 کیلویی دوو مدل LM-۹۱۴۰S", "ماشین لباسشویی 9 کیلوگرم اتوماتیک دوو مدل LM-9140", true}, // colour only
		{"washer", "ماشین لباسشویی پاکشوما 8 کیلویی مدل S8 W", "ماشین لباسشویی 8 کیلوگرم اتوماتیک پاکشوما مدل S8 W", true},
		{"washer", "ماشین لباسشویی پاکشوما مدل S8 W", "ماشین لباسشویی 8 کیلوگرم پاکشوما مدل S8 W", false}, // short code, size unsure
		{"washer", "ماشین لباسشویی ال جی مدل MH8265DIS", "ماشین لباسشویی ال جی مدل MH8265", false},
		{"washer", "ماشین لباسشویی دوو 8 کیلویی مدل LM-830S", "ماشین لباسشویی دوو 9 کیلویی مدل LM-830S", false},
		{"tv", "تلویزیون ال ای دی سامسونگ سری U8000F مدل 55u8000f سایز 55 اینچ", "تلویزیون 55 اینچ ال ای دی هوشمند سامسونگ مدل U8000F", true},
		{"tv", "تلویزیون 50 اینچ سامسونگ مدل U8000F", "تلویزیون 55 اینچ سامسونگ مدل U8000F", false},
		{"tv", "تلویزیون سامسونگ مدل U8000F", "تلویزیون 55 اینچ سامسونگ مدل U8000F", false},
		{"airconditioner", "کولر گازی کازوکی 24 هزار مدل IAC-24CH-XA-A-ID", "کولر گازی اسپلیت دیواری 24000 دور ثابت کازوکی مدل IAC-24CH/XA/A/ID", true},
		{"refrigerator", "یخچال فریزر الکترواستیل 20 فوت مدل پایا پلاس ES۲۰", "یخچال فریزر الکترواستیل 20 فوت مدل پایا ES20", false},
		{"washer", "ماشین لباسشویی استوک بوش 8 کیلویی مدل WAN24200ME", "ماشین لباسشویی 8 کیلویی بوش مدل WAN24200ME", false},
		{"airfryer", "سرخ کن بدون روغن فیلیپس مدل NA230", "هواپز 6.2 لیتر فیلیپس مدل NA231/00", false},
	} {
		k := kind(t, tc.kind)
		if got := k.Same(k.Read(tc.a), k.Read(tc.b)); got != tc.want {
			t.Errorf("%s Same(%q, %q) = %v (%+v %+v)", tc.kind, tc.a, tc.b, got, k.Read(tc.a), k.Read(tc.b))
		}
	}
}

func TestReadSize(t *testing.T) {
	for _, tc := range []struct {
		kind, title string
		size        float64
		model       string
	}{
		{"airconditioner", "کولر گازی زانتی ۳۰۰۰۰ مدل ZMSB-30HO1RAAA", 30000, "ZMSB-30HO1RAAA"},
		{"airconditioner", "کولر گازی 24 هزار ایوولی مدل EVCIS-24K-MD-1", 24000, "EVCIS-24K-MD-1"},
		{"washer", "ماشین لباسشویی پاکشوما 9.6‌ کیلویی مدل NA۹", 9.6, "NA9"},
		{"tv", "تلویزیون شیائومی مدل TV A 2026 سایز 50 اینچ", 50, "TV A 2026"},
		{"airfryer", "سرخ کن هواپز 6 لیتری تاپسون AF-T1065", 6, "AF-T1065"},
		{"vacuum", "جاروبرقی 2000 وات سایا مدل FOTUN", 0, "FOTUN"},
	} {
		if f := kind(t, tc.kind).Read(tc.title); f.Size != tc.size || f.Model != tc.model {
			t.Errorf("Read(%q) = %+v", tc.title, f)
		}
	}
}

func TestFacts(t *testing.T) {
	rows := func(pairs ...string) (out []shop.SpecRow) {
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, shop.SpecRow{Title: pairs[i], Value: pairs[i+1]})
		}
		return out
	}
	got, d := kind(t, "washer").facts(rows("گرید انرژی", "+++A", "عرض", "۵۹.۵ سانتی‌متر", "عمق", "635 میلی متر"), rows("ارتفاع", "85", "عرض", "61"))
	if d != (Dimensions{Width: 59.5, Height: 85, Depth: 63.5}) || got[0] != (Fact{"energy", "A+++"}) {
		t.Errorf("washer %v %v", got, d)
	}
	got, d = kind(t, "tv").facts(rows("توان خروجی کلی صدا", "20 وات", "ابعاد تلویزیون با پایه", "۸۴x۱۲۳۰x۷۱۰ میلی‌متر"))
	if d != (Dimensions{Width: 123, Height: 71, Depth: 8.4}) || len(got) != 1 {
		t.Errorf("tv %v %v", got, d)
	}
	if _, d = kind(t, "refrigerator").facts(rows("ارتفاع", "370 سانتی متر", "عرض", "120 سانتی متر")); d != (Dimensions{Width: 120}) {
		t.Errorf("an impossible height: %v", d)
	}
	// Which side is which cannot be told for another kind.
	if _, d = kind(t, "airfryer").facts(rows("ابعاد", "30x40x35 سانتی متر")); d != (Dimensions{}) {
		t.Errorf("air fryer %v", d)
	}
}

type fakeShops struct {
	pages   map[string][]shop.Listing // by query
	other   map[string][]shop.Listing // by shop code
	delay   time.Duration
	lookups int
	down    []string
}

func (f *fakeShops) Codes() []string { return []string{"digikala", "technolife"} }
func (f *fakeShops) SearchPage(_ context.Context, q string, _ int) ([]shop.Listing, []string, bool) {
	return f.pages[q], f.down, false
}
func (f *fakeShops) SearchShop(ctx context.Context, code, q string) ([]shop.Listing, error) {
	f.lookups++
	select {
	case <-time.After(f.delay):
		return f.other[code], nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func (f *fakeShops) Listing(_ context.Context, ref shop.Ref) (shop.Listing, error) {
	for _, ls := range f.pages {
		for _, l := range ls {
			if l.Ref == ref {
				return l, nil
			}
		}
	}
	return shop.Listing{}, errors.New("not found")
}
func (f *fakeShops) Specs(context.Context, shop.Ref) (shop.ProductSpecs, error) {
	return shop.ProductSpecs{}, errors.New("no table")
}

func listing(code, id, title string, price int64) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: code, ID: id}, Title: title, PriceTomans: &price, InStock: price > 0}
}

func TestSearchShowsAModelOnceWithBothShops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shops := &fakeShops{
			pages: map[string][]shop.Listing{"ماشین لباسشویی دوو": {
				listing("digikala", "1", "ماشین لباسشویی 9 کیلوگرم اتوماتیک دوو مدل LM-9120W", 120),
				listing("digikala", "2", "ماشین لباسشویی 9 کیلوگرم بوش مدل WAN24200ME", 200),
				listing("digikala", "3", "شلنگ ماشین لباسشویی", 1),
			}},
			other: map[string][]shop.Listing{"technolife": {listing("technolife", "9", "ماشین لباسشویی دوو 9 کیلویی مدل LM9120W", 110)}},
		}
		s := New(shops)
		k := kind(t, "washer")
		r, ok := s.Search(t.Context(), k, Choice{}, "ماشین لباسشویی دوو", 1)
		if !ok || len(r.Products) != 2 || r.Comparing {
			t.Fatalf("got %+v", r)
		}
		first, second := r.Products[0], r.Products[1]
		if len(first.Offers) != 2 || *first.Price != 110 || first.Ref.String() != "technolife:9" || first.Missing != nil {
			t.Errorf("first %+v", first)
		}
		if len(second.Missing) != 1 || second.Missing[0] != "technolife" {
			t.Errorf("second %+v", second)
		}
		// What a shop lacks is remembered, and still said.
		shops.lookups = 0
		if r, _ = s.Search(t.Context(), k, Choice{}, "ماشین لباسشویی دوو", 1); shops.lookups != 1 || len(r.Products[1].Missing) != 1 {
			t.Errorf("%d lookups, %+v", shops.lookups, r.Products[1])
		}
	})
}

func TestSearchSaysWhenComparingWasCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		shops := &fakeShops{delay: time.Minute, pages: map[string][]shop.Listing{"تلویزیون": {listing("digikala", "1", "تلویزیون 55 اینچ سونی مدل 55S30", 5)}}}
		r, ok := New(shops).Search(t.Context(), kind(t, "tv"), Choice{}, "", 1)
		if !ok || !r.Comparing || len(r.Products) != 1 || r.Products[0].Missing != nil {
			t.Errorf("got %v %+v", ok, r)
		}
	})
}

func TestSearchKeepsToTheChoice(t *testing.T) {
	k := kind(t, "washer")
	choice, _ := k.Choice("large")
	shops := &fakeShops{pages: map[string][]shop.Listing{choice.Queries[0]: {
		listing("digikala", "1", "ماشین لباسشویی 8 کیلویی دوو مدل LM-830S", 1),
		listing("digikala", "2", "ماشین لباسشویی 12 کیلویی دوو مدل LM-1230S", 2),
		listing("digikala", "3", "ماشین لباسشویی دوو مدل LM-7777S", 3),
	}}}
	r, _ := New(shops).Search(t.Context(), k, choice, "", 1)
	var got []string
	for _, p := range r.Products {
		got = append(got, p.Ref.ID)
	}
	if strings.Join(got, ",") != "2,3" {
		t.Errorf("got %v", got)
	}
}

func TestSearchFailsOnlyWhenEveryShopDoes(t *testing.T) {
	shops := &fakeShops{down: []string{"technolife"}}
	if r, ok := New(shops).Search(t.Context(), kind(t, "tv"), Choice{}, "", 1); !ok || len(r.FailedShops) != 1 {
		t.Errorf("one down: %v %+v", ok, r)
	}
	shops.down = shops.Codes()
	if _, ok := New(shops).Search(t.Context(), kind(t, "tv"), Choice{}, "", 1); ok {
		t.Error("all down, still ok")
	}
}

func TestCompareNamesWhatItCouldNotRead(t *testing.T) {
	shops := &fakeShops{pages: map[string][]shop.Listing{"": {listing("digikala", "1", "تلویزیون 55 اینچ سونی مدل 55S30", 5)}}}
	s := New(shops)
	items, failed, err := s.Compare(t.Context(), kind(t, "tv"), []shop.Ref{{Shop: "digikala", ID: "404"}, {Shop: "digikala", ID: "1"}})
	if err != nil || len(items) != 1 || len(failed) != 1 || items[0].Ref.ID != "1" {
		t.Errorf("got %+v %v %v", items, failed, err)
	}
	if _, _, err := s.Compare(t.Context(), kind(t, "tv"), []shop.Ref{{Shop: "digikala", ID: "404"}}); err == nil {
		t.Error("nothing read, no error")
	}
}

func TestCandidatesAlsoSearchTheWantedMaker(t *testing.T) {
	k := kind(t, "washer")
	choice, _ := k.Choice("medium")
	price := int64(100_000_000)
	listing := func(id, title string) shop.Listing {
		return shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: id}, Title: title, PriceTomans: &price, InStock: true}
	}
	shops := &fakeShops{pages: map[string][]shop.Listing{
		choice.Queries[0]:     {listing("1", "ماشین لباسشویی 8 کیلویی اسنوا مدل SWM-A81S")},
		k.Query + " " + "بوش": {listing("2", "ماشین لباسشویی 9 کیلویی بوش مدل WAN24200ME"), listing("3", "ماشین لباسشویی 12 کیلویی بوش مدل WGA254X0ME")},
	}}
	got, ok := New(shops).Candidates(t.Context(), k, choice, "bosch")
	if !ok || len(got) != 2 {
		t.Fatalf("%d candidates, want the Snowa and the 9 kg Bosch", len(got))
	}
	if got, _ = New(shops).Candidates(t.Context(), k, choice, ""); len(got) != 1 {
		t.Errorf("%d candidates without a maker", len(got))
	}
}
