package partfill

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
	"shop-assist/internal/shop/digikala"
	"shop-assist/internal/shop/technolife"
)

// TestLiveHunt lets the real model search the real shops for products whose
// titles find nothing there. Run with PARTFILL_LIVE=1 and the OPENAI_*
// settings of .env, from a network that reaches both shops. It logs what the
// model searched and picked; it fails only when a pick is plainly another model.
func TestLiveHunt(t *testing.T) {
	if os.Getenv("PARTFILL_LIVE") != "1" {
		t.Skip("set PARTFILL_LIVE=1 to ask the real model and shops")
	}
	var fallbacks []string
	if f := os.Getenv("OPENAI_FALLBACK_MODELS"); f != "" {
		fallbacks = strings.Split(f, ",")
	}
	chat, err := llm.New(llm.Options{BaseURL: os.Getenv("OPENAI_BASE_URL"), APIKey: os.Getenv("OPENAI_API_KEY"),
		Model: os.Getenv("OPENAI_MODEL"), FallbackModels: fallbacks, Timeout: 60 * time.Second,
		Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	dk, err := digikala.New(digikala.Options{BaseURL: "https://api.digikala.com"})
	if err != nil {
		t.Fatal(err)
	}
	tl, err := technolife.New(technolife.Options{})
	if err != nil {
		t.Fatal(err)
	}
	shops, err := shop.NewRegistry(dk, tl)
	if err != nil {
		t.Fatal(err)
	}
	f := New(Options{Shops: shops, Store: &fakeStore{}, Chat: chat, HuntTimeout: 40 * time.Second, Trace: t.Logf})

	cases := []struct {
		category builder.Category
		title    string
		mustHave []string // Latin words every pick's title must hold
	}{
		{builder.Power, "منبع تغذیه گرین مدل GP400A-ECO Rev3.1", []string{"400"}},
		{builder.Storage, "اس اس دی اینترنال SATA III دیتا پلاس مدل SSD DATA PLUS DP800 120GB ظرفیت 120 گیگابایت", []string{"120"}},
		{builder.Case, "کیس کامپیوتر گرین مدل AVA", []string{"ava"}},
	}
	for _, c := range cases {
		from := shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: "x"}, Title: c.title}
		f.failed = time.Time{} // one relay stall should not skip the rest
		f.miss("technolife", partkey.ModelWords("", c.title), true)
		picks := f.hunt(context.Background(), c.category, from, "technolife")
		t.Logf("%s: %d pick(s)", c.title, len(picks))
		for _, p := range picks {
			t.Logf("   -> technolife:%s %s", p.Ref.ID, p.Title)
			for _, w := range c.mustHave {
				if !strings.Contains(strings.ToLower(p.Title), w) {
					t.Errorf("%q picked for %q", p.Title, c.title)
				}
			}
		}
	}
}
