package partfill

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

type fakeShops struct {
	mu    sync.Mutex
	shops map[string][]shop.Listing
	asked []string
}

func (f *fakeShops) Codes() []string { return []string{"digikala", "technolife"} }

func (f *fakeShops) SearchShop(_ context.Context, code, query string) ([]shop.Listing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, code+": "+query)
	return f.shops[code], nil
}

type fakeStore struct {
	mu       sync.Mutex
	observed []shop.Listing
	selling  map[shop.Ref][]string
}

func (s *fakeStore) ObserveProducts(_ context.Context, _ builder.Category, _ string, l []shop.Listing) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.observed = append(s.observed, l...)
	return nil
}

func (s *fakeStore) PartShops(_ context.Context, refs []shop.Ref) (map[shop.Ref][]string, error) {
	return s.selling, nil
}

type fakeMatch struct {
	mu        sync.Mutex
	calls     [][]string
	undecided int // the first calls that cannot decide
}

func (m *fakeMatch) Decide(_ context.Context, _ builder.Category, l []shop.Listing) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer func() { m.undecided-- }()
	var refs []string
	for _, x := range l {
		refs = append(refs, x.Ref.String())
	}
	m.calls = append(m.calls, refs)
	return m.undecided <= 0
}

func dk(id, title string) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: id}, Title: title}
}
func tl(id, title string) shop.Listing {
	return shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: id}, Title: title}
}

func technolifeCases() *fakeShops {
	return &fakeShops{shops: map[string][]shop.Listing{"technolife": {
		tl("10698", "کیس کامپیوتر گرین مدل Ava"),
		tl("11", "کیس کامپیوتر گرین مدل AVA Plus"),
		tl("12", "کیس کامپیوتر گرین مدل HOMA"),
	}}}
}

func TestFillTakesListingsWithAllModelWords(t *testing.T) {
	shops, store := technolifeCases(), &fakeStore{}
	f := New(Options{Shops: shops, Store: store})
	got := f.Fill(context.Background(), builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")}, 8)
	// Ava and AVA Plus both hold "ava"; the matcher tells them apart. HOMA is left out.
	if len(got) != 2 || got[0].Ref.ID != "10698" || got[1].Ref.ID != "11" || len(store.observed) != 2 {
		t.Fatalf("got %+v, stored %d", got, len(store.observed))
	}
	if len(shops.asked) != 1 || shops.asked[0] != "technolife: کیس کامپیوتر گرین مدل AVA" {
		t.Fatalf("asked %q", shops.asked)
	}
	// Asked once per shop and part for a while.
	f.Fill(context.Background(), builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")}, 8)
	if len(shops.asked) != 1 {
		t.Fatalf("asked again: %q", shops.asked)
	}
}

func TestFillSkipsShopsThatAlreadySellThePart(t *testing.T) {
	shops := technolifeCases()
	ref := shop.Ref{Shop: "digikala", ID: "485047"}
	store := &fakeStore{selling: map[shop.Ref][]string{ref: {"digikala", "technolife"}}}
	if got := New(Options{Shops: shops, Store: store}).Fill(context.Background(), builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")}, 8); len(got) != 0 || len(shops.asked) != 0 {
		t.Fatalf("got %+v, asked %q", got, shops.asked)
	}
}

func TestBackgroundComparesEachPartWithWhatItFound(t *testing.T) {
	shops, store, match := technolifeCases(), &fakeStore{}, &fakeMatch{}
	f := New(Options{Shops: shops, Store: store, Match: match, Quiet: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx)
	f.Enqueue(builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA"), dk("9", "کیس کامپیوتر گرین مدل HOMA")})
	deadline := time.Now().Add(2 * time.Second)
	for {
		match.mu.Lock()
		n := len(match.calls)
		match.mu.Unlock()
		if n == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	match.mu.Lock()
	defer match.mu.Unlock()
	if len(match.calls) != 2 {
		t.Fatalf("calls %v", match.calls)
	}
	// The shop lists the very AVA, so AVA Plus needs no question.
	want := map[string]int{"digikala:485047": 2, "digikala:9": 2}
	for _, call := range match.calls {
		if want[call[0]] != len(call) {
			t.Fatalf("call %v", call)
		}
	}
}

func TestBackgroundWaitsWhileHeld(t *testing.T) {
	shops, store, match := technolifeCases(), &fakeStore{}, &fakeMatch{}
	f := New(Options{Shops: shops, Store: store, Match: match, Quiet: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx)
	release := f.Hold()
	f.Enqueue(builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")})
	time.Sleep(80 * time.Millisecond)
	shops.mu.Lock()
	asked := len(shops.asked)
	shops.mu.Unlock()
	if asked != 0 {
		t.Fatalf("worked while held: %q", shops.asked)
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		match.mu.Lock()
		n := len(match.calls)
		match.mu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("did not work after release")
}

// queryShops answers each query with its own listings.
type queryShops struct {
	mu      sync.Mutex
	byQuery map[string][]shop.Listing
	asked   []string
}

func (q *queryShops) Codes() []string { return []string{"digikala", "technolife"} }

func (q *queryShops) SearchShop(_ context.Context, code, query string) ([]shop.Listing, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, code+": "+query)
	return q.byQuery[query], nil
}

// scriptedChat searches "Green GP400A" once, then names the listings.
type scriptedChat struct {
	answer string
	seen   [][]llm.Message
}

func (c *scriptedChat) Converse(_ context.Context, m []llm.Message, tools []llm.Tool) (llm.Reply, error) {
	c.seen = append(c.seen, m)
	if len(m) == 2 {
		return llm.Reply{ToolCalls: []llm.ToolCall{{ID: "1", Name: "search_shop", Arguments: `{"query":"Green GP400A"}`}}}, nil
	}
	return llm.Reply{Content: c.answer}, nil
}

func TestBackgroundLetsTheModelSearchWhenTheTitleFindsNothing(t *testing.T) {
	price := int64(11000000)
	rev := shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: "77"}, Title: "پاور گرین GP400A-ECO Rev3.1", PriceTomans: &price}
	other := tl("78", "پاور گرین GP400A-EVO")
	shops := &queryShops{byQuery: map[string][]shop.Listing{"Green GP400A": {rev, other}}}
	chat := &scriptedChat{answer: `Found it: {"same":["77","999"]}`}
	store, match := &fakeStore{}, &fakeMatch{}
	f := New(Options{Shops: shops, Store: store, Match: match, Chat: chat, Quiet: time.Millisecond})
	from := dk("3092855", "منبع تغذیه گرین مدل GP400A-ECO Rev3.1")
	f.work(context.Background(), builder.Power, []shop.Listing{from})
	if len(chat.seen) != 0 {
		t.Fatal("the model searched for a part that was not a pick")
	}
	f.huntAll(context.Background(), builder.Power, []shop.Listing{from})

	if n := len(shops.asked); n != 4 || shops.asked[2] != "technolife: گرین GP400A-ECO" || shops.asked[3] != "technolife: Green GP400A" {
		t.Fatalf("asked %q", shops.asked)
	}
	// The search's results reach the model; an id no search returned is dropped.
	if got := chat.seen[1][3].Content; got == "" || !strings.Contains(got, "77 | پاور گرین GP400A-ECO Rev3.1 | 11000000") {
		t.Fatalf("tool result %q", got)
	}
	if len(match.calls) != 1 || len(match.calls[0]) != 2 || match.calls[0][1] != "technolife:77" {
		t.Fatalf("matcher calls %v", match.calls)
	}
	if len(store.observed) != 1 || store.observed[0].Ref.ID != "77" {
		t.Fatalf("stored %+v", store.observed)
	}
	// Not again within a day.
	f.huntAll(context.Background(), builder.Power, []shop.Listing{from})
	if len(chat.seen) != 2 {
		t.Fatalf("model asked %d times", len(chat.seen))
	}
}

func TestHuntsStopAtTheHourlyCap(t *testing.T) {
	f := New(Options{HuntsPerHour: 2})
	for i, code := range []string{"a", "b", "c"} {
		f.miss(code, []string{"ava"}, true)
		if got, want := f.huntDue(code, []string{"ava"}), i < 2; got != want {
			t.Fatalf("hunt %d due=%v", i, got)
		}
	}
}

func TestNoHuntWhenTheTitleFoundTheShopsListing(t *testing.T) {
	shops, chat := technolifeCases(), &scriptedChat{answer: `{"same":[]}`}
	f := New(Options{Shops: shops, Store: &fakeStore{}, Match: &fakeMatch{}, Chat: chat})
	from := dk("485047", "کیس کامپیوتر گرین مدل AVA")
	f.work(context.Background(), builder.Case, []shop.Listing{from})
	f.huntAll(context.Background(), builder.Case, []shop.Listing{from})
	if len(chat.seen) != 0 {
		t.Fatalf("model asked %d times", len(chat.seen))
	}
}

func TestPickIsHuntedWithoutAnEarlierTitleSearch(t *testing.T) {
	price := int64(11000000)
	rev := shop.Listing{Ref: shop.Ref{Shop: "technolife", ID: "77"}, Title: "پاور گرین GP400A-ECO Rev3.1", PriceTomans: &price}
	shops := &queryShops{byQuery: map[string][]shop.Listing{"Green GP400A": {rev}}}
	chat := &scriptedChat{answer: `{"same":["77"]}`}
	match := &fakeMatch{}
	f := New(Options{Shops: shops, Store: &fakeStore{}, Match: match, Chat: chat})
	// The background search saw the listing with its English title; the
	// interview hands over the pick without it.
	f.work(context.Background(), builder.Power, []shop.Listing{{Ref: shop.Ref{Shop: "digikala", ID: "1"},
		Title: "منبع تغذیه گرین مدل GP400A-ECO Rev3.1", TitleEn: "Green GP400A-ECO Rev3.1 Power Supply"}})
	f.huntAll(context.Background(), builder.Power, []shop.Listing{dk("1", "منبع تغذیه گرین مدل GP400A-ECO Rev3.1")})
	if len(match.calls) != 1 || match.calls[0][1] != "technolife:77" {
		t.Fatalf("matcher calls %v, searches %q", match.calls, shops.asked)
	}
}

func TestUndecidedComparisonsAreTriedAgain(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	match := &fakeMatch{undecided: 1} // the relay fails once
	f := New(Options{Shops: technolifeCases(), Store: &fakeStore{}, Match: match, Now: func() time.Time { return now }})
	f.work(context.Background(), builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")})
	if len(match.calls) != 1 || len(f.retries) != 1 {
		t.Fatalf("calls %d, queued %d", len(match.calls), len(f.retries))
	}
	f.retryComparisons(context.Background())
	if len(match.calls) != 1 {
		t.Fatal("retried before its time")
	}
	now = now.Add(compareRetry)
	f.retryComparisons(context.Background())
	if len(match.calls) != 2 || len(f.retries) != 0 || match.calls[1][0] != "digikala:485047" {
		t.Fatalf("calls %v, queued %d", match.calls, len(f.retries))
	}
}

func TestComparisonsStopAfterTheirTries(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	match := &fakeMatch{undecided: 100}
	f := New(Options{Shops: technolifeCases(), Store: &fakeStore{}, Match: match, Now: func() time.Time { return now }})
	f.work(context.Background(), builder.Case, []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")})
	for range 10 {
		now = now.Add(compareRetry)
		f.retryComparisons(context.Background())
	}
	if len(match.calls) != compareTries || len(f.retries) != 0 {
		t.Fatalf("calls %d, queued %d", len(match.calls), len(f.retries))
	}
}

func TestCompareDecidesNowAndLeavesTheRestForLater(t *testing.T) {
	shops, store, match := technolifeCases(), &fakeStore{}, &fakeMatch{undecided: 1}
	f := New(Options{Shops: shops, Store: store, Match: match})
	f.Compare(context.Background(), map[builder.Category][]shop.Listing{builder.Case: {dk("485047", "کیس کامپیوتر گرین مدل AVA")}})
	// AVA Plus is not asked about: the shop lists the very title.
	if len(match.calls) != 1 || strings.Join(match.calls[0], " ") != "digikala:485047 technolife:10698" {
		t.Fatalf("calls %v", match.calls)
	}
	if len(f.retries) != 1 {
		t.Fatalf("retries %+v", f.retries)
	}
}

// Digikala gives an English title too, Technolife only the same Persian one.
func TestFillFindsThePersianTitleOfAPartWithAnEnglishOne(t *testing.T) {
	title := "کیس گیمینگ لیان لی مدل Lancool 216"
	shops := &fakeShops{shops: map[string][]shop.Listing{"technolife": {tl("1", title), tl("2", "کیس لیان لی مدل Lancool 207")}}}
	from := dk("40000011", title)
	from.TitleEn = "Lian Li Lancool 216 Gaming Case"
	got := New(Options{Shops: shops, Store: &fakeStore{}}).Fill(context.Background(), builder.Case, []shop.Listing{from}, 8)
	if len(got) != 1 || got[0].Ref.ID != "1" {
		t.Fatalf("got %+v", got)
	}
}

// Production, 2026-12-13: the other shop's listing was found and thrown away
// because it splits the model's code elsewhere, so nothing ever compared them.
func TestFillKeepsAModelSplitElsewhere(t *testing.T) {
	shops := &fakeShops{shops: map[string][]shop.Listing{"technolife": {tl("448447", "کیس کامپیوتر اوست مدل AQ-15TG-B"), tl("519011", "کیس کامپیوتر گیمینگ اوست مدل AQ17TG-B")}}}
	got := New(Options{Shops: shops, Store: &fakeStore{}}).Fill(context.Background(), builder.Case, []shop.Listing{dk("21356335", "کیس کامپیوتر گیمینگ اوست مدل AQ15 TG B")}, 8)
	if len(got) != 1 || got[0].Ref.ID != "448447" {
		t.Fatalf("got %+v", got)
	}
}

// Production, 2026-12-16: the full title found another model that looks like
// the part, and that ended the search before the part itself was found.
func TestALookAlikeDoesNotEndTheSearch(t *testing.T) {
	title := "مادربرد گیگابایت مدل B760M DS3H DDR4 rev. 1.0"
	shops := &queryShops{byQuery: map[string][]shop.Listing{
		title: {tl("127821", "مادربرد گیگابایت مدل B760M DS3H AX DDR4 rev. 1.0")},
		"مادربرد گیگابایت B760M DS3H DDR4": {tl("578025", title)},
	}}
	got := New(Options{Shops: shops, Store: &fakeStore{}}).Fill(context.Background(), builder.Motherboard, []shop.Listing{dk("13842466", title)}, 8)
	if len(got) != 2 || got[1].Ref.ID != "578025" {
		t.Fatalf("got %+v, asked %q", got, shops.asked)
	}
}

// An office PC named after its case is not a case.
func TestFillLeavesOutOtherKindsOfProduct(t *testing.T) {
	shops := &fakeShops{shops: map[string][]shop.Listing{"technolife": {tl("169431", "کامپیوتر اداری گرین مدل Homa Core i7 4790 16GB 1T 500GB SSD")}}}
	if got := New(Options{Shops: shops, Store: &fakeStore{}}).Fill(context.Background(), builder.Case, []shop.Listing{dk("3215746", "کیس کامپیوتر گرین مدل HOMA")}, 8); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

type lonelyStore struct {
	fakeStore
	listed   chan struct{}
	compared []shop.Ref
}

func (s *lonelyStore) PartsCompared(_ context.Context, refs []shop.Ref) error {
	s.compared = append(s.compared, refs...)
	return nil
}

func (s *lonelyStore) SingleShopListings(context.Context, time.Duration, time.Duration, int) (map[builder.Category][]shop.Listing, error) {
	defer close(s.listed)
	return map[builder.Category][]shop.Listing{builder.Case: {dk("485047", "کیس کامپیوتر گرین مدل AVA")}}, nil
}

func TestSweepQueuesStoredPartsOfOneShop(t *testing.T) {
	store := &lonelyStore{listed: make(chan struct{})}
	f := New(Options{Shops: technolifeCases(), Store: store})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.Sweep(ctx); close(done) }()
	<-store.listed
	<-f.wake
	cancel()
	<-done
	if len(f.queue[builder.Case]) != 1 {
		t.Fatalf("queue %+v", f.queue)
	}
}

// silentShops does not answer.
type silentShops struct{ fakeShops }

func (*silentShops) SearchShop(context.Context, string, string) ([]shop.Listing, error) {
	return nil, shop.ErrUnavailable
}

// Production, 2026-12-18: the RTX 5050 both shops sell was marked compared
// when it was queued, and a comparison that never ran hid it for a day.
func TestOnlyFinishedComparisonsAreRecorded(t *testing.T) {
	part := []shop.Listing{dk("485047", "کیس کامپیوتر گرین مدل AVA")}
	for name, c := range map[string]struct {
		shops Shops
		match *fakeMatch
		want  int
	}{
		"compared":                {technolifeCases(), &fakeMatch{}, 1},
		"undecided":               {technolifeCases(), &fakeMatch{undecided: 1}, 0},
		"the shop did not answer": {&silentShops{}, &fakeMatch{}, 0},
	} {
		store := &lonelyStore{}
		New(Options{Shops: c.shops, Store: store, Match: c.match}).work(context.Background(), builder.Case, part)
		if len(store.compared) != c.want {
			t.Errorf("%s: recorded %v", name, store.compared)
		}
	}
}

// Production, 2026-12-16: "CT16" names a laptop and a desktop module, and the
// one both shops sell kept the other from being searched.
func TestPartsThatShareModelWordsAreSearchedApart(t *testing.T) {
	laptop := "رم لپ تاپ DDR4 تک کاناله 3200 مگاهرتز CL22 کروشیال مدل CT16 ظرفیت 16 گیگابایت"
	desktop := "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 کروشیال مدل CT16 ظرفیت 16 گیگابایت"
	shops := &queryShops{byQuery: map[string][]shop.Listing{desktop: {tl("3", desktop)}}}
	got := New(Options{Shops: shops, Store: &fakeStore{}}).Fill(context.Background(), builder.Memory, []shop.Listing{dk("1", laptop), tl("2", laptop), dk("4", desktop)}, 8)
	if len(got) != 1 || got[0].Ref.ID != "3" {
		t.Fatalf("got %+v, asked %q", got, shops.asked)
	}
}

// Production, 2026-12-16: PRIME Z790-P D4 was found for the CSM board first,
// and so never compared with the very same board of the other shop.
func TestAListingFoundForTwoPartsIsComparedWithBoth(t *testing.T) {
	csm, plain := "مادربرد ایسوس مدل PRIME Z790-P D4-CSM", "مادربرد ایسوس مدل PRIME Z790-P D4"
	shops := &queryShops{byQuery: map[string][]shop.Listing{csm: {tl("24014", plain)}, plain: {tl("24014", plain)}}}
	f := New(Options{Shops: shops, Store: &fakeStore{}})
	targets := f.lookup(context.Background(), builder.Motherboard, []shop.Listing{dk("1", csm), dk("2", plain)}, 8, 1)
	if len(targets) != 2 || len(targets[0].found) != 1 || len(targets[1].found) != 1 {
		t.Fatalf("targets %+v", targets)
	}
}

type brokenShops struct{ queryShops }

func (*brokenShops) SearchShop(context.Context, string, string) ([]shop.Listing, error) {
	return nil, shop.ErrUnavailable
}

// Production, 2026-12-16: a Technolife error counted as "not sold there".
func TestASearchTheShopDidNotAnswerIsMadeAgain(t *testing.T) {
	f := New(Options{Shops: &brokenShops{}, Store: &fakeStore{}})
	ava := dk("485047", "کیس کامپیوتر گرین مدل AVA")
	f.Fill(context.Background(), builder.Case, []shop.Listing{ava}, 8)
	if f.silent[ava.Ref] != 1 || !f.due("technolife", ava.Title) {
		t.Fatalf("silent %v", f.silent)
	}
}
