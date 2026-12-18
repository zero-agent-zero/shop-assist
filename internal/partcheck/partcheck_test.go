package partcheck

import (
	"context"
	"errors"
	"strings"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

type fakeChat struct {
	reply string
	err   error
	calls int
	last  []llm.Message
}

func (f *fakeChat) Chat(_ context.Context, msgs []llm.Message) (string, error) {
	f.calls++
	f.last = msgs
	return f.reply, f.err
}

type memStore map[shop.Ref]bool

func (m memStore) ListingVerdicts(_ context.Context, _ builder.Category, refs []shop.Ref) (map[shop.Ref]bool, error) {
	out := map[shop.Ref]bool{}
	for _, r := range refs {
		if v, ok := m[r]; ok {
			out[r] = v
		}
	}
	return out, nil
}

func (m memStore) SaveListingVerdicts(_ context.Context, _ builder.Category, v map[shop.Ref]bool) error {
	for r, ok := range v {
		m[r] = ok
	}
	return nil
}

func listing(id, title string) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: id}, Title: title}
}

func refs(ls []shop.Listing) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.Ref.ID)
	}
	return out
}

func TestFilterDropsWhatTheModelRejectsAndRemembers(t *testing.T) {
	chat := &fakeChat{reply: "```json\n{\"match\": [1, 3, 9]}\n```"}
	store := memStore{}
	c := New(Options{Chat: chat, Store: store})
	in := []shop.Listing{
		listing("1", "اس اس دی سامسونگ 980 1TB"),
		listing("2", "تاچ ال سی دی گوشی شیائومی"),
		listing("3", "هارد اینترنال وسترن دیجیتال 2TB"),
	}
	kept, unchecked := c.Filter(context.Background(), builder.Storage, in)
	if got := strings.Join(refs(kept), ","); got != "1,3" || len(unchecked) != 0 {
		t.Fatalf("kept %s unchecked %d", got, len(unchecked))
	}
	if !strings.HasPrefix(chat.last[0].Content, Step+"\n") || !strings.Contains(chat.last[1].Content, "2. تاچ ال سی دی") {
		t.Fatalf("prompt: %+v", chat.last)
	}
	// A second search reuses the stored verdicts.
	kept, _ = c.Filter(context.Background(), builder.Storage, in)
	if chat.calls != 1 || len(kept) != 2 {
		t.Fatalf("calls %d kept %d", chat.calls, len(kept))
	}
}

func TestFilterLeavesListingsUncheckedWhenTheModelFails(t *testing.T) {
	store := memStore{{Shop: "digikala", ID: "1"}: true, {Shop: "digikala", ID: "2"}: false}
	c := New(Options{Chat: &fakeChat{err: errors.New("relay down")}, Store: store})
	in := []shop.Listing{listing("1", "a"), listing("2", "b"), listing("3", "c")}
	kept, unchecked := c.Filter(context.Background(), builder.CPU, in)
	if strings.Join(refs(kept), ",") != "1" || strings.Join(refs(unchecked), ",") != "3" {
		t.Fatalf("kept %v unchecked %v", refs(kept), refs(unchecked))
	}
}

func TestFilterRespectsTheBudget(t *testing.T) {
	chat := &fakeChat{reply: `{"match":[1]}`}
	c := New(Options{Chat: chat, Allow: func() bool { return false }})
	kept, unchecked := c.Filter(context.Background(), builder.CPU, []shop.Listing{listing("1", "a")})
	if chat.calls != 0 || len(kept) != 0 || len(unchecked) != 1 {
		t.Fatalf("calls %d kept %d unchecked %d", chat.calls, len(kept), len(unchecked))
	}
}

func TestParse(t *testing.T) {
	got, err := Parse(`sure: {"match":[2, 0, 7, 3]}`, 3)
	if err != nil || got[0] || !got[1] || !got[2] {
		t.Fatalf("%v %v", got, err)
	}
	if _, err := Parse("no json", 2); err == nil {
		t.Fatal("want error")
	}
}

func TestEveryCategoryIsDescribed(t *testing.T) {
	for _, c := range []builder.Category{builder.CPU, builder.Motherboard, builder.Memory, builder.Storage,
		builder.Graphics, builder.Power, builder.Cooler, builder.Case} {
		if what[c] == "" {
			t.Errorf("no description for %s", c)
		}
	}
}

func TestFilterDropsCaseFansWhateverTheModelSays(t *testing.T) {
	// A stored verdict from before the rule said the fan was a case.
	store := memStore{{Shop: "digikala", ID: "2"}: true}
	chat := &fakeChat{reply: `{"match":[1,2]}`}
	c := New(Options{Chat: chat, Store: store})
	in := []shop.Listing{
		listing("1", "کیس کامپیوتر مستر تک مدل T300 Normal Fan"),
		listing("2", "فن کیس گرین مدل GF120-FSB"),
		listing("3", "فن\u200cکیس دیپ کول مدل XFAN 80"),
	}
	kept, unchecked := c.Filter(context.Background(), builder.Case, in)
	if got := strings.Join(refs(kept), ","); got != "1" || len(unchecked) != 0 {
		t.Fatalf("kept %s unchecked %d", got, len(unchecked))
	}
	if strings.Contains(chat.last[1].Content, "فن") && strings.Contains(chat.last[1].Content, "XFAN") {
		t.Fatalf("a case fan was sent to the model: %s", chat.last[1].Content)
	}
}
