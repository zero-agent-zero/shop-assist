package partmatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/postgres"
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

type fakeStore struct {
	ids     map[shop.Ref]int64
	matches map[postgres.MatchPair]bool
	merged  []postgres.MatchPair
}

func (s *fakeStore) PartIDs(_ context.Context, refs []shop.Ref) (map[shop.Ref]int64, error) {
	out := map[shop.Ref]int64{}
	for _, r := range refs {
		if id, ok := s.ids[r]; ok {
			out[r] = id
		}
	}
	return out, nil
}

func (s *fakeStore) ListingMatches(_ context.Context, pairs []postgres.MatchPair) (map[postgres.MatchPair]bool, error) {
	out := map[postgres.MatchPair]bool{}
	for _, p := range pairs {
		if v, ok := s.matches[p]; ok {
			out[p] = v
		}
	}
	return out, nil
}

func (s *fakeStore) SaveListingMatches(_ context.Context, v map[postgres.MatchPair]bool) error {
	for p, same := range v {
		s.matches[p] = same
	}
	return nil
}

func (s *fakeStore) MergeListingParts(_ context.Context, a, b shop.Ref) (bool, error) {
	s.merged = append(s.merged, postgres.OrderedPair(a, b))
	return true, nil
}

func ref(shopCode, id string) shop.Ref { return shop.Ref{Shop: shopCode, ID: id} }

func listing(shopCode, id, title string) shop.Listing {
	return shop.Listing{Ref: ref(shopCode, id), Title: title}
}

func newStore(refs ...shop.Ref) *fakeStore {
	s := &fakeStore{ids: map[shop.Ref]int64{}, matches: map[postgres.MatchPair]bool{}}
	for i, r := range refs {
		s.ids[r] = int64(i + 1)
	}
	return s
}

func TestMergeJoinsTheGroupedPairsAndStoresEveryAnswer(t *testing.T) {
	dk1, dk2, tl1, tl2 := ref("digikala", "1"), ref("digikala", "2"), ref("technolife", "1"), ref("technolife", "2")
	store := newStore(dk1, dk2, tl1, tl2)
	chat := &fakeChat{reply: `Sure: {"groups":[[1,3]]}`}
	m := New(Options{Chat: chat, Store: store})
	m.Merge(context.Background(), builder.Graphics, []shop.Listing{
		listing("digikala", "1", "کارت گرافیک ایسوس Dual RTX 4060 OC 8GB"), listing("digikala", "2", "RTX 4060 Ti"),
		listing("technolife", "1", "ایسوس Dual GeForce RTX 4060 OC Edition 8GB GDDR6"), listing("technolife", "2", "RTX 3060"),
	})
	if chat.calls != 1 {
		t.Fatalf("calls = %d", chat.calls)
	}
	if len(store.merged) != 1 || store.merged[0] != postgres.OrderedPair(dk1, tl1) {
		t.Fatalf("merged = %+v", store.merged)
	}
	// All four cross-shop pairs got a verdict; only one is "same".
	if len(store.matches) != 4 || !store.matches[postgres.OrderedPair(dk1, tl1)] || store.matches[postgres.OrderedPair(dk2, tl2)] {
		t.Fatalf("matches = %+v", store.matches)
	}
	if !strings.Contains(chat.last[1].Content, "[technolife]") || !strings.HasPrefix(chat.last[0].Content, Step) {
		t.Fatalf("prompt = %+v", chat.last)
	}
}

func TestMergeAsksOncePerPair(t *testing.T) {
	dk, tl := ref("digikala", "1"), ref("technolife", "1")
	store := newStore(dk, tl)
	chat := &fakeChat{reply: `{"groups":[]}`}
	m := New(Options{Chat: chat, Store: store})
	list := []shop.Listing{listing("digikala", "1", "a b 100"), listing("technolife", "1", "a b 100 x")}
	m.Merge(context.Background(), builder.CPU, list)
	m.Merge(context.Background(), builder.CPU, list)
	if chat.calls != 1 || len(store.merged) != 0 {
		t.Fatalf("calls = %d, merged = %+v", chat.calls, store.merged)
	}
	// A stored "same" is joined again without asking.
	store.matches[postgres.OrderedPair(dk, tl)] = true
	m.Merge(context.Background(), builder.CPU, list)
	if chat.calls != 1 || len(store.merged) != 1 {
		t.Fatalf("calls = %d, merged = %+v", chat.calls, store.merged)
	}
}

func TestMergeSkipsWhatNeedsNoVerdict(t *testing.T) {
	chat := &fakeChat{reply: `{"groups":[[1,2]]}`}
	// Same shop only, one part, or an unstored listing: no call.
	cases := map[string]struct {
		store *fakeStore
		list  []shop.Listing
	}{
		"one shop":  {newStore(ref("digikala", "1"), ref("digikala", "2")), []shop.Listing{listing("digikala", "1", "x"), listing("digikala", "2", "y")}},
		"unstored":  {newStore(ref("digikala", "1")), []shop.Listing{listing("digikala", "1", "x"), listing("technolife", "1", "y")}},
		"same part": {&fakeStore{ids: map[shop.Ref]int64{ref("digikala", "1"): 7, ref("technolife", "1"): 7}, matches: map[postgres.MatchPair]bool{}}, []shop.Listing{listing("digikala", "1", "x"), listing("technolife", "1", "y")}},
	}
	for name, c := range cases {
		New(Options{Chat: chat, Store: c.store}).Merge(context.Background(), builder.Memory, c.list)
		if chat.calls != 0 {
			t.Fatalf("%s: asked the model", name)
		}
	}
}

func TestMergeLeavesPartsApartWhenTheModelFailsOrBudgetIsUsed(t *testing.T) {
	dk, tl := ref("digikala", "1"), ref("technolife", "1")
	list := []shop.Listing{listing("digikala", "1", "x"), listing("technolife", "1", "y")}
	for name, o := range map[string]Options{
		"error":  {Chat: &fakeChat{err: errors.New("down")}},
		"junk":   {Chat: &fakeChat{reply: "no idea"}},
		"budget": {Chat: &fakeChat{reply: `{"groups":[[1,2]]}`}, Allow: func() bool { return false }},
	} {
		store := newStore(dk, tl)
		o.Store = store
		New(o).Merge(context.Background(), builder.Power, list)
		if len(store.merged) != 0 || len(store.matches) != 0 {
			t.Fatalf("%s: merged %+v, stored %+v", name, store.merged, store.matches)
		}
	}
}

func TestParseIgnoresBadNumbersAndRepeats(t *testing.T) {
	got, err := Parse(`{"groups":[[1,9,2],[2,3],[4]]}`, 3)
	if err != nil || len(got) != 1 || len(got[0]) != 2 || got[0][0] != 0 || got[0][1] != 1 {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := Parse("none", 3); err == nil {
		t.Fatal("no JSON accepted")
	}
}

func TestMergeBacksOffAfterAFailedCall(t *testing.T) {
	dk, tl := ref("digikala", "1"), ref("technolife", "1")
	store := newStore(dk, tl)
	chat := &fakeChat{err: errors.New("slow")}
	now := time.Unix(1000, 0)
	m := New(Options{Chat: chat, Store: store, Now: func() time.Time { return now }})
	list := []shop.Listing{listing("digikala", "1", "x"), listing("technolife", "1", "y")}
	m.Merge(context.Background(), builder.CPU, list)
	now = now.Add(30 * time.Second)
	m.Merge(context.Background(), builder.CPU, list)
	// A failed call is sent again, maxTries calls in all, before the pause.
	if chat.calls != maxTries {
		t.Fatalf("calls = %d during backoff", chat.calls)
	}
	now = now.Add(time.Minute)
	m.Merge(context.Background(), builder.CPU, list)
	if chat.calls != 2*maxTries {
		t.Fatalf("calls = %d after backoff", chat.calls)
	}
}

func TestStoredOnlyJoinsKnownPairsWithoutAsking(t *testing.T) {
	dk, tl, tl2 := ref("digikala", "1"), ref("technolife", "1"), ref("technolife", "2")
	store := newStore(dk, tl, tl2)
	store.matches[postgres.OrderedPair(dk, tl)] = true
	chat := &fakeChat{reply: `{"groups":[[1,3]]}`}
	New(Options{Chat: chat, Store: store, StoredOnly: true}).Merge(context.Background(), builder.Graphics, []shop.Listing{
		listing("digikala", "1", "x"), listing("technolife", "1", "y"), listing("technolife", "2", "z")})
	if chat.calls != 0 || len(store.merged) != 1 || store.merged[0] != postgres.OrderedPair(dk, tl) || len(store.matches) != 1 {
		t.Fatalf("calls %d, merged %+v, stored %+v", chat.calls, store.merged, store.matches)
	}
}

func TestDecideReportsPairsLeftWithoutAVerdict(t *testing.T) {
	dk, tl := ref("digikala", "9489619"), ref("technolife", "38231")
	store := newStore(dk, tl)
	chat := &fakeChat{err: errors.New("slow")}
	now := time.Unix(1000, 0)
	m := New(Options{Chat: chat, Store: store, Now: func() time.Time { return now }})
	list := []shop.Listing{listing("digikala", "9489619", "منبع تغذیه کامپیوتر گرین مدل POWER 400 ECO GREEN"),
		listing("technolife", "38231", "پاور کامپیوتر گرین مدل GP400A-ECO Rev3.1")}
	if m.Decide(context.Background(), builder.Power, list) {
		t.Fatal("decided although the call failed")
	}
	// During the pause after a failure the model is not asked: still undecided.
	chat.err, chat.reply = nil, `{"groups":[]}`
	now = now.Add(20 * time.Second)
	if m.Decide(context.Background(), builder.Power, list) || chat.calls != maxTries {
		t.Fatalf("decided during the pause (calls %d)", chat.calls)
	}
	now = now.Add(time.Minute)
	if !m.Decide(context.Background(), builder.Power, list) || chat.calls != maxTries+1 {
		t.Fatalf("not decided after the pause (calls %d)", chat.calls)
	}
	// A stored verdict, "not the same" included, decides it without a call.
	if !m.Decide(context.Background(), builder.Power, list) || chat.calls != maxTries+1 {
		t.Fatalf("asked again (calls %d)", chat.calls)
	}
}

// Identical titles are joined while the relay is down, and over a wrong
// verdict stored earlier.
func TestSameTitlesJoinWithoutTheModel(t *testing.T) {
	dk, tl := ref("digikala", "14487529"), ref("technolife", "77660")
	list := []shop.Listing{listing("digikala", "14487529", "کیس کامپیوتر گرین مدل Hiwa Plus"), listing("technolife", "77660", "کیس کامپیوتر گرین مدل Hiwa Plus")}
	for _, o := range []Options{{Chat: &fakeChat{err: errors.New("down")}}, {StoredOnly: true}} {
		store := newStore(dk, tl)
		store.matches[postgres.OrderedPair(dk, tl)] = false
		o.Store = store
		if !New(o).Decide(context.Background(), builder.Case, list) || len(store.merged) != 1 || !store.matches[postgres.OrderedPair(dk, tl)] {
			t.Fatalf("merged %+v, stored %+v", store.merged, store.matches)
		}
	}
}

// A call reads maxListings titles; the ones still without a twin go first.
func TestAskReadsListingsWithoutATwinFirst(t *testing.T) {
	var list []shop.Listing
	var refs []shop.Ref
	add := func(l shop.Listing) { list, refs = append(list, l), append(refs, l.Ref) }
	for i := range maxListings / 2 {
		title := fmt.Sprintf("کیس کامپیوتر اوست مدل AQ%d TG", 100+i)
		add(listing("digikala", fmt.Sprint(i), title))
		add(listing("technolife", fmt.Sprint(i), title))
	}
	add(listing("digikala", "900", "کیس گرین Ava"))
	add(listing("technolife", "901", "کیس گرین مدل آوا"))
	chat := &fakeChat{reply: `{"groups":[[1,2]]}`}
	store := newStore(refs...)
	if New(Options{Chat: chat, Store: store}).Decide(context.Background(), builder.Case, list); !store.matches[postgres.OrderedPair(ref("digikala", "900"), ref("technolife", "901"))] {
		t.Fatal("the pair found last was not asked about")
	}
}

// Colour does not count: the same title in another colour joins without the
// model, over an older "not the same".
func TestColourDoesNotKeepListingsApart(t *testing.T) {
	plain := listing("technolife", "81967", "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C")
	white := listing("digikala", "17807892", "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C WHITE")
	black := listing("digikala", "17807796", "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C مشکی")
	store := newStore(plain.Ref, white.Ref, black.Ref)
	store.matches[postgres.OrderedPair(plain.Ref, white.Ref)] = false
	New(Options{StoredOnly: true, Store: store}).Decide(context.Background(), builder.Case, []shop.Listing{plain, white, black})
	if len(store.merged) != 2 {
		t.Fatalf("merged %+v", store.merged)
	}
}

// Titles that agree on maker, model and numbers join while the relay is down.
func TestOneModelWordedDifferentlyJoinsWithoutTheModel(t *testing.T) {
	a := listing("digikala", "21980868", "رم دسکتاپ 16 گیگابایتی کروشیال مدل CT16G4DFRA32A، نوع DDR4 با فرکانس 3200 مگاهرتز و تایمینگ CL22، ماژول U-DIMM با 288 پین و ولتاژ کاری 1.2 ولت")
	b := listing("technolife", "30096", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 کروشیال مدل CT16G4DFRA32A ظرفیت 16 گیگابایت")
	store := newStore(a.Ref, b.Ref)
	New(Options{Chat: &fakeChat{err: errors.New("down")}, Store: store}).Decide(context.Background(), builder.Memory, []shop.Listing{a, b})
	if len(store.merged) != 1 {
		t.Fatalf("merged %+v", store.merged)
	}
}

// The model once joined a two-stick kit to a single stick.
func TestAVerdictNeverJoinsWhatTheTitlesSetApart(t *testing.T) {
	a := listing("digikala", "1", "رم دسکتاپ DDR4 دو کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت")
	b := listing("technolife", "2", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت")
	store := newStore(a.Ref, b.Ref)
	New(Options{Chat: &fakeChat{reply: `{"groups":[[1,2]]}`}, Store: store}).Decide(context.Background(), builder.Memory, []shop.Listing{a, b})
	if len(store.merged) != 0 {
		t.Fatalf("merged %+v", store.merged)
	}
}

// A long result list takes more than one call, so no open pair is dropped.
func TestEveryOpenPairIsAskedAbout(t *testing.T) {
	var list []shop.Listing
	var refs []shop.Ref
	for i := range maxListings {
		for shopCode, title := range map[string]string{"digikala": "کیس اوست مدل AQ%d", "technolife": "کیس اوست مدل AQ%d MESH"} {
			l := listing(shopCode, fmt.Sprint(i), fmt.Sprintf(title, 100+i))
			list, refs = append(list, l), append(refs, l.Ref)
		}
	}
	chat := &fakeChat{reply: `{"groups":[]}`}
	store := newStore(refs...)
	if !New(Options{Chat: chat, Store: store}).Decide(context.Background(), builder.Case, list) || chat.calls != 2 {
		t.Fatalf("undecided, or %d calls", chat.calls)
	}
	for i := range maxListings {
		if _, ok := store.matches[postgres.OrderedPair(ref("digikala", fmt.Sprint(i)), ref("technolife", fmt.Sprint(i)))]; !ok {
			t.Fatalf("pair %d was not asked about", i)
		}
	}
}
