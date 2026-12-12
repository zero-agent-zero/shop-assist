package partmatch

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// liveCase is one search's listings from both shops, with the pairs (by
// listing index) that are the same product. Every other cross-shop pair is
// a different product. Titles are as the shops wrote them on 2026-12-11.
type liveCase struct {
	category builder.Category
	listings []shop.Listing
	same     [][2]int
}

func dk(title string) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: title}, Title: title}
}
func tl(title string) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: title}, Title: title}
}

var liveCases = []liveCase{
	{builder.Case, []shop.Listing{
		dk("کیس کامپیوتر گرین مدل AVA"), dk("کیس کامپیوتر گرین مدل AVA Plus"), dk("کیس کامپیوتر گرین مدل HOMA"),
		tl("کیس کامپیوتر گرین مدل Ava"), tl("کیس کامپیوتر گرین مدل AVA Plus"), tl("کیس کامپیوتر گرین مدل ORAMAN PLUS"),
	}, [][2]int{{0, 3}, {1, 4}}},
	{builder.Power, []shop.Listing{
		dk("منبع تغذیه کامپیوتر گرین مدل GP300A-ECO"), dk("منبع تغذیه کامپیوتر گرین مدل GP300A-ECO Rev3.1"), dk("منبع تغذیه کامپیوتر 300W وات گرین مدل GP300A-ECO Plus"),
		tl("پاور کامپیوتر گرین مدل GP300A-ECO Rev3.1"), tl("منبع تغذیه کامپیوتر گرین مدل GP500A-ECO Rev3.1"),
	}, [][2]int{{1, 3}}},
	{builder.Graphics, []shop.Listing{
		dk("کارت گرافیک مبتنی بر NVIDIA ایسوس مدل  Dual GeForce RTX™ 4060 OC Edition 8GB GDDR6"),
		dk("کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 Ti OC Edition 8GB GDDR6"),
		tl("کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 OC Edition 8GB"),
		tl("کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 EVO OC Edition 8GB"),
		tl("کارت گرافیک ایسوس مدل  Dual GeForce RTX 4060 Ti OC Edition 16GB"),
		tl("کارت گرافیک ایسوس مدل  Dual GeForce RTX 4060 Ti OC Edition 8GB"),
	}, [][2]int{{0, 2}, {1, 5}}},
	{builder.CPU, []shop.Listing{
		dk("پردازنده مرکزی ای ام دی مدل Ryzen 5 7500X3D-Tray"), dk("پردازنده مرکزی ای ام دی مدل Ryzen 5 7600X-Tray"),
		tl("پردازنده مرکزی ای ام دی مدل Ryzen 5 7500X3D Tray"), tl("پردازنده ای ام دی مدل Ryzen 5 9600X Tray"),
	}, [][2]int{{0, 2}}},
}

// TestLiveMatch asks the real model. Run with PARTMATCH_LIVE=1 and the
// OPENAI_* settings of .env.
func TestLiveMatch(t *testing.T) {
	if os.Getenv("PARTMATCH_LIVE") != "1" {
		t.Skip("set PARTMATCH_LIVE=1 to ask the real model")
	}
	var fallbacks []string
	if f := os.Getenv("OPENAI_FALLBACK_MODELS"); f != "" {
		fallbacks = strings.Split(f, ",")
	}
	chat, err := llm.New(llm.Options{BaseURL: os.Getenv("OPENAI_BASE_URL"), APIKey: os.Getenv("OPENAI_API_KEY"),
		Model: os.Getenv("OPENAI_MODEL"), FallbackModels: fallbacks, Timeout: 60 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	wrong := 0
	for _, c := range liveCases {
		var reply string
		for try := 0; try < 3; try++ {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			reply, err = chat.Chat(ctx, Prompt(c.category, c.listings))
			cancel()
			if err == nil {
				break
			}
		}
		if err != nil {
			t.Fatalf("%s: %v", c.category, err)
		}
		groups, err := Parse(reply, len(c.listings))
		if err != nil {
			t.Fatalf("%s: %v in %q", c.category, err, reply)
		}
		got := map[[2]int]bool{}
		for _, g := range groups {
			for i := range g {
				for j := i + 1; j < len(g); j++ {
					a, b := min(g[i], g[j]), max(g[i], g[j])
					got[[2]int{a, b}] = true
				}
			}
		}
		want := map[[2]int]bool{}
		for _, p := range c.same {
			want[p] = true
		}
		for i := range c.listings {
			for j := i + 1; j < len(c.listings); j++ {
				if c.listings[i].Ref.Shop == c.listings[j].Ref.Shop {
					continue
				}
				p := [2]int{i, j}
				if got[p] != want[p] {
					wrong++
					t.Errorf("%s: %q / %q: model says same=%v", c.category, c.listings[i].Title, c.listings[j].Title, got[p])
				}
			}
		}
		t.Logf("%s reply: %s", c.category, reply)
	}
	t.Logf("%d wrong pairs", wrong)
}
