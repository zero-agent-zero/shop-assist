package homeset

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"shop-assist/internal/appliance"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// fakeShops lists washers and refrigerators at the given prices, in millions.
type fakeShops map[string][]int64

func (f fakeShops) Candidates(_ context.Context, kind appliance.Kind, _ appliance.Choice, _ string) ([]*appliance.Product, bool) {
	var out []*appliance.Product
	for i, m := range f[kind.Code] {
		price := m * million
		out = append(out, &appliance.Product{Ref: shop.Ref{Shop: "a", ID: fmt.Sprint(kind.Code, i)}, Title: fmt.Sprint(kind.Code, " ", m), Price: &price})
	}
	return out, f != nil
}
func (fakeShops) Complete(context.Context, appliance.Kind, *appliance.Product) {}

type fakeChat func(payload string) (string, error)

func (f fakeChat) Chat(_ context.Context, m []llm.Message) (string, error) { return f(m[1].Content) }

func yes() bool { return true }

func answers(budget int64, wants map[string]string) Answers {
	return Answers{People: "couple", Area: "medium", Wants: wants, BudgetTomans: budget * million}
}

func TestSizesFollowTheHome(t *testing.T) {
	wants := map[string]string{"refrigerator": must, "washer": must, "tv": nice, "microwave": must}
	for _, tc := range []struct {
		people, area string
		guests       bool
		want         string
	}{
		{"couple", "small", false, "small small small small"},
		{"couple", "medium", false, "medium medium medium small"},
		{"family", "large", true, "large medium large medium"},
		{"large", "small", false, "medium large small large"},
	} {
		plan, err := NewPlan(Answers{People: tc.people, Area: tc.area, Guests: tc.guests, Wants: wants})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, n := range plan.Needs {
			got[n.Kind] = n.Choice
		}
		if s := strings.Join([]string{got["refrigerator"], got["washer"], got["tv"], got["microwave"]}, " "); s != tc.want {
			t.Errorf("%s in a %s home: %s, want %s", tc.people, tc.area, s, tc.want)
		}
		if g := plan.Guide; g.Economy <= 0 || g.Economy >= g.Balanced || g.Balanced >= g.Premium {
			t.Errorf("guide %+v", g)
		}
	}
}

func TestEveryChoiceHasPrices(t *testing.T) {
	for _, k := range appliance.Kinds {
		for _, c := range k.Choices {
			if p := going(k.Code, c.Code); p[0] <= 0 || p[0] > p[1] || p[1] > p[2] {
				t.Errorf("%s %s: %v", k.Code, c.Code, p)
			}
		}
	}
}

func TestInvalidAnswers(t *testing.T) {
	good := answers(100, map[string]string{"washer": must})
	for name, change := range map[string]func(*Answers){
		"people":   func(a *Answers) { a.People = "" },
		"kind":     func(a *Answers) { a.Wants = map[string]string{"piano": must} },
		"nothing":  func(a *Answers) { a.Wants = nil },
		"screen":   func(a *Answers) { a.Wants = map[string]string{"tv": must}; a.Screen = "huge" },
		"priority": func(a *Answers) { a.Priorities = []string{"rgb"} },
		"note":     func(a *Answers) { a.Note = strings.Repeat("a", 301) },
	} {
		a := good
		change(&a)
		if _, err := NewPlan(a); !errors.Is(err, ErrInvalidAnswers) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAIPicksAreKeptWithinTheBudget(t *testing.T) {
	shops := fakeShops{"washer": {20, 95, 120, 150, 220}, "refrigerator": {100, 150, 180, 400}}
	seen := ""
	chat := fakeChat(func(payload string) (string, error) {
		seen = payload
		// The dearest of both: 620, far over 300.
		return "```json\n" + `{"picks":{"washer":"c3","refrigerator":"c3"},"why":{"washer":"w","refrigerator":"r"}}` + "\n```", nil
	})
	got, err := NewSuggester(shops, chat).Suggest(t.Context(), answers(300, map[string]string{"washer": must, "refrigerator": must}), "fa", yes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(seen, "washer 20\"") {
		t.Error("a washer far below the going price was offered to the AI")
	}
	if got.TotalTomans > got.BudgetTomans || got.ByRules || len(got.Items) != 2 {
		raw, _ := json.Marshal(got)
		t.Fatalf("%s", raw)
	}
	for _, item := range got.Items {
		if item.Why != "" && *item.Product.Price != map[string]int64{"washer": 220, "refrigerator": 400}[item.Kind]*million {
			t.Errorf("%s keeps the reason written for another model", item.Kind)
		}
	}
}

func TestWithoutAnAnswerTheRulesPick(t *testing.T) {
	shops := fakeShops{"washer": {95, 120, 150}}
	for name, chat := range map[string]Chat{
		"no AI":   nil,
		"failure": fakeChat(func(string) (string, error) { return "", llm.ErrUnavailable }),
		"prose":   fakeChat(func(string) (string, error) { return "sorry", nil }),
		"unknown": fakeChat(func(string) (string, error) { return `{"picks":{"washer":"c99"}}`, nil }),
	} {
		got, err := NewSuggester(shops, chat).Suggest(t.Context(), answers(130, map[string]string{"washer": must}), "fa", yes)
		if err != nil || !got.ByRules || *got.Items[0].Product.Price != 120*million || len(got.Items[0].Alternatives) != 2 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestBudgetDecidesWhatIsLeftOut(t *testing.T) {
	shops := fakeShops{"washer": {95, 120}, "refrigerator": {150}, "microwave": {30}}
	wants := map[string]string{"washer": must, "refrigerator": nice, "microwave": nice, "iron": must}
	got, err := NewSuggester(shops, nil).Suggest(t.Context(), answers(150, wants), "fa", yes)
	if err != nil {
		t.Fatal(err)
	}
	left := map[string]string{}
	for _, l := range got.LeftOut {
		left[l.Kind] = l.Reason
	}
	if len(got.Items) != 2 || left["refrigerator"] != "budget" || left["iron"] != "none" || got.TotalTomans > 150*million {
		t.Errorf("%+v", got)
	}
	var short *BudgetShortError
	if _, err = NewSuggester(shops, nil).Suggest(t.Context(), answers(90, wants), "fa", yes); !errors.As(err, &short) || short.MinTomans != 95*million {
		t.Errorf("musts over the budget: %v", err)
	}
	if _, err = NewSuggester(fakeShops(nil), nil).Suggest(t.Context(), answers(90, wants), "fa", yes); !errors.Is(err, ErrNoShop) {
		t.Errorf("no shop: %v", err)
	}
}

func TestABrandTheShopsDoNotSellIsReplaced(t *testing.T) {
	a := answers(300, map[string]string{"washer": must})
	a.Brands = map[string]string{"washer": "lg"}
	got, err := NewSuggester(fakeShops{"washer": {120, 150}}, nil).Suggest(t.Context(), a, "fa", yes)
	if err != nil || len(got.Items) != 1 || !got.Items[0].OtherOrigin {
		t.Errorf("%+v, %v", got, err)
	}
	for _, brands := range []map[string]string{{"washer": "nobody"}, {"tv": "lg"}} {
		a.Brands = brands
		if _, err := NewPlan(a); !errors.Is(err, ErrInvalidAnswers) {
			t.Errorf("%v was accepted", brands)
		}
	}
}

func TestValidateSet(t *testing.T) {
	item := SetItem{ID: "1", Kind: "washer", Name: "LM", Ref: "digikala:1", URL: "https://example.com/", Quantity: 1}
	own := SetItem{ID: "2", Name: "فرش", Quantity: 2}
	const id = "0123456789abcdef01234567"
	if err := (Set{ID: id, Name: "خانهٔ مامان", Items: []SetItem{item, own}}).Validate(); err != nil {
		t.Fatal(err)
	}
	twice, script, noRef, none := item, item, item, own
	twice.ID, script.URL, noRef.Ref, none.Quantity = "3", "javascript:alert(1)", "", 0
	for name, items := range map[string][]SetItem{"two of a kind": {item, twice}, "script link": {script}, "no ref": {noRef}, "quantity": {none}, "same id": {own, own}} {
		if (Set{ID: id, Items: items}).Validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, set := range []Set{{}, {ID: "../" + id[3:]}, {ID: id, Name: " x"}, {ID: id, Name: strings.Repeat("x", 61)}} {
		if set.Validate() == nil {
			t.Errorf("id %q, name %q was accepted", set.ID, set.Name)
		}
	}
}
