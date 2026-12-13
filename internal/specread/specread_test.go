package specread

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

var testNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

type fakeChat struct {
	reply    string
	err      error
	calls    atomic.Int32
	started  chan struct{}      // optional: receives once per call
	release  chan struct{}      // optional: Chat blocks until closed
	messages chan []llm.Message // optional: records the request
}

func (f *fakeChat) Chat(ctx context.Context, messages []llm.Message) (string, error) {
	f.calls.Add(1)
	if f.messages != nil {
		f.messages <- messages
	}
	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.release != nil {
		<-f.release
	}
	return f.reply, f.err
}

type memStore struct {
	mu    sync.Mutex
	rows  map[string]Cached
	saves int
	saved chan Cached // optional: receives every save
}

func newMemStore() *memStore { return &memStore{rows: map[string]Cached{}} }

func storeKey(id shop.Ref, c builder.Category) string { return flightKey(id, c) }

func (s *memStore) CachedSpecRead(_ context.Context, id shop.Ref, c builder.Category) (Cached, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[storeKey(id, c)]
	return row, ok, nil
}

func (s *memStore) SaveSpecRead(_ context.Context, read Cached) error {
	s.mu.Lock()
	s.rows[storeKey(read.Ref, read.Category)] = read
	s.saves++
	s.mu.Unlock()
	if s.saved != nil {
		s.saved <- read
	}
	return nil
}

func (s *memStore) row(id shop.Ref, c builder.Category) (Cached, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.rows[storeKey(id, c)]
	return row, ok
}

func (s *memStore) saveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

var ryzenSpecs = shop.ProductSpecs{
	Title: "پردازنده ای ام دی Ryzen 5 7600 / AMD Ryzen 5 7600",
	Rows: []shop.SpecRow{
		{Group: "مشخصات کلی", Title: "سوکت", Value: "AM5"},
		{Group: "مشخصات کلی", Title: "توان مصرفی", Value: "65 وات (PPT 88 وات)"},
	},
}

type counter struct{ n atomic.Int32 }

func (c *counter) load(specs shop.ProductSpecs, err error) func(context.Context) (shop.ProductSpecs, error) {
	return func(context.Context) (shop.ProductSpecs, error) {
		c.n.Add(1)
		return specs, err
	}
}

func allowWith(ok bool, n *atomic.Int32) func() bool {
	return func() bool {
		n.Add(1)
		return ok
	}
}

func newTestReader(chat Chatter, store Store) *Reader {
	return NewReader(Options{Chat: chat, Store: store, Model: "m", Now: func() time.Time { return testNow }})
}

func TestPromptListsOnlyCategoryFields(t *testing.T) {
	msgs := Prompt(builder.CPU, ryzenSpecs, nil)
	if len(msgs) != 2 || msgs[0].Role != "system" || msgs[1].Role != "user" {
		t.Fatalf("messages = %+v", msgs)
	}
	system := msgs[0].Content
	if !strings.Contains(system, "\nCategory: cpu\n") && !strings.HasPrefix(system, "Category: cpu\n") {
		t.Errorf("system lacks the Category line:\n%s", system)
	}
	for _, want := range []string{"socket", "powerWatts", "matchesCategory", "null", "PPT", "Max Turbo Power"} {
		if !strings.Contains(system, want) {
			t.Errorf("system lacks %q:\n%s", want, system)
		}
	}
	for _, bad := range []string{"wattage", "formFactors"} {
		if strings.Contains(system, bad) {
			t.Errorf("system mentions %q:\n%s", bad, system)
		}
	}
	board := Prompt(builder.Motherboard, ryzenSpecs, nil)[0].Content
	for _, want := range []string{"EATX", "ATX", "MATX", "ITX", "Category: motherboard"} {
		if !strings.Contains(board, want) {
			t.Errorf("motherboard system lacks %q", want)
		}
	}
	user := msgs[1].Content
	for _, want := range []string{ryzenSpecs.Title, "\nسوکت: AM5"} {
		if !strings.Contains(user, want) {
			t.Errorf("user lacks %q:\n%s", want, user)
		}
	}
	bare := Prompt(builder.CPU, shop.ProductSpecs{Title: "Ryzen"}, nil)[1].Content
	if bare != "Product: Ryzen" {
		t.Errorf("title-only user = %q", bare)
	}
	long := shop.ProductSpecs{Title: "T"}
	for range 1000 {
		long.Rows = append(long.Rows, shop.SpecRow{Title: "عنوان", Value: "مقدار طولانی"})
	}
	if n := len([]rune(Prompt(builder.CPU, long, nil)[1].Content)); n > 6000 {
		t.Errorf("user message has %d runes", n)
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		name     string
		category builder.Category
		reply    string
		specs    builder.Specs
		fields   []string
		matches  bool
	}{
		{"fenced", builder.CPU, "```json\n{\"matchesCategory\":true,\"socket\":\"AM5\",\"powerWatts\":88}\n```",
			builder.Specs{Socket: "AM5", PowerWatts: 88}, []string{"socket", "powerWatts"}, true},
		{"prose", builder.CPU, "Sure! {\"socket\":\"Socket AM5\",\"powerWatts\":\"88 W\"} Hope it helps {x}",
			builder.Specs{Socket: "AM5", PowerWatts: 88}, []string{"socket", "powerWatts"}, true},
		{"persian digits", builder.CPU, `{"socket":"AM5","powerWatts":"۸۸ وات"}`,
			builder.Specs{Socket: "AM5", PowerWatts: 88}, []string{"socket", "powerWatts"}, true},
		{"unknown values", builder.CPU, `{"socket":"AM9","powerWatts":9999,"wattage":650}`,
			builder.Specs{}, nil, true},
		{"nulls", builder.CPU, `{"socket":null,"powerWatts":null}`, builder.Specs{}, nil, true},
		{"not a cpu", builder.CPU, `{"matchesCategory":false,"socket":"AM5"}`, builder.Specs{}, nil, false},
		{"case", builder.Case, `{"formFactors":["ATX","mini-itx"]}`,
			builder.Specs{FormFactors: []string{"ATX", "ITX"}}, []string{"formFactors"}, true},
		{"motherboard", builder.Motherboard, `{"formFactor":"Micro-ATX","memory":"ddr5","socket":"LGA 1700"}`,
			builder.Specs{Socket: "LGA1700", Memory: "DDR5", FormFactor: "MATX"}, []string{"socket", "memory", "formFactor"}, true},
		{"thousands comma", builder.Power, `{"wattage":"1,200 W"}`,
			builder.Specs{Wattage: 1200}, []string{"wattage"}, true},
		{"persian thousands", builder.Power, `{"wattage":"۱٬۲۰۰ وات"}`,
			builder.Specs{Wattage: 1200}, []string{"wattage"}, true},
		{"thousands dot", builder.Power, `{"wattage":"1.000 W"}`,
			builder.Specs{Wattage: 1000}, []string{"wattage"}, true},
		{"no space", builder.Power, `{"wattage":"850W"}`,
			builder.Specs{Wattage: 850}, []string{"wattage"}, true},
		{"wattage floor", builder.Power, `{"wattage":50}`, builder.Specs{}, nil, true},
		{"power floor", builder.CPU, `{"socket":"AM5","powerWatts":3}`,
			builder.Specs{Socket: "AM5"}, []string{"socket"}, true},
		{"graphics floor", builder.Graphics, `{"powerWatts":"4 W"}`, builder.Specs{}, nil, true},
		{"matches string false", builder.CPU, `{"matchesCategory":"False","socket":"AM5"}`, builder.Specs{}, nil, false},
		{"matches string true", builder.CPU, `{"matchesCategory":"TRUE","socket":"AM5"}`,
			builder.Specs{Socket: "AM5"}, []string{"socket"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse(tc.category, tc.reply)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if !reflect.DeepEqual(got.Specs, tc.specs) || !reflect.DeepEqual(got.AIFields, tc.fields) || got.MatchesCategory != tc.matches {
				t.Errorf("Parse = %+v, want specs %+v fields %v matches %v", got, tc.specs, tc.fields, tc.matches)
			}
		})
	}
	for _, reply := range []string{"no json here", "{broken"} {
		if _, err := Parse(builder.CPU, reply); !errors.Is(err, ErrUnavailable) {
			t.Errorf("Parse(%q) err = %v, want ErrUnavailable", reply, err)
		}
	}
}

func TestReadUsesCompleteCacheWithoutExpiry(t *testing.T) {
	store := newMemStore()
	store.rows[storeKey(dk(7), builder.CPU)] = Cached{
		Ref: dk(7), Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: boolPtr(true)}, AIFields: []string{"socket"},
		MatchesCategory: true, Model: "m", ParserVersion: ParserVersion, ReadAt: testNow.AddDate(-1, 0, 0),
	}
	chat := &fakeChat{reply: `{}`}
	var loads counter
	var allows atomic.Int32
	got, err := newTestReader(chat, store).Read(context.Background(), dk(7), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil {
		t.Fatal(err)
	}
	want := Result{Specs: builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: boolPtr(true)}, AIFields: []string{"socket"}, FieldSources: map[string]string{"socket": "table", "powerWatts": "parsed", "integratedGraphics": "parsed"}, MatchesCategory: true, Cached: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Read = %+v, want %+v", got, want)
	}
	if loads.n.Load() != 0 || allows.Load() != 0 || chat.calls.Load() != 0 {
		t.Errorf("load %d allow %d chat %d, want none", loads.n.Load(), allows.Load(), chat.calls.Load())
	}
}

func TestReadRereadsStaleCache(t *testing.T) {
	stale := []Cached{
		{ParserVersion: 0, ReadAt: testNow},
		{ParserVersion: 3, ReadAt: testNow},
	}
	for _, row := range stale {
		store := newMemStore()
		row.Ref, row.Category, row.Specs = dk(7), builder.CPU, builder.Specs{Socket: "AM4"}
		store.rows[storeKey(dk(7), builder.CPU)] = row
		chat := &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`}
		var loads counter
		var allows atomic.Int32
		got, err := newTestReader(chat, store).Read(context.Background(), dk(7), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
		if err != nil {
			t.Fatal(err)
		}
		if got.Cached || got.Specs.Socket != "AM5" || chat.calls.Load() != 1 {
			t.Errorf("Read = %+v, chat calls %d", got, chat.calls.Load())
		}
		if saved, _ := store.row(dk(7), builder.CPU); saved.Specs.Socket != "AM5" || saved.ParserVersion != ParserVersion || !saved.ReadAt.Equal(testNow) {
			t.Errorf("row not replaced: %+v", saved)
		}
	}
}

func TestReadStoresValidFieldsEvenWithTitleOnly(t *testing.T) {
	store := newMemStore()
	chat := &fakeChat{reply: `{"matchesCategory":true,"socket":"AM5","powerWatts":88}`}
	var loads counter
	var allows atomic.Int32
	r := newTestReader(chat, store)
	got, err := r.Read(context.Background(), dk(1), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil {
		t.Fatal(err)
	}
	wantRow := Cached{Ref: dk(1), Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: boolPtr(true)},
		AIFields: []string{"powerWatts"}, FieldSources: map[string]string{"socket": "parsed", "powerWatts": "table", "integratedGraphics": "parsed"}, Title: "پردازنده ای ام دی Ryzen 5 7600", TitleEn: "AMD Ryzen 5 7600", MatchesCategory: true, Model: "m", ParserVersion: ParserVersion, ReadAt: testNow,
		TableReadAt: timePtr(testNow)} // the table was read: not read again
	if row, ok := store.row(dk(1), builder.CPU); !ok || !reflect.DeepEqual(row, wantRow) {
		t.Errorf("saved %+v, want %+v", row, wantRow)
	}
	if got.Cached || !reflect.DeepEqual(got.Specs, wantRow.Specs) {
		t.Errorf("Read = %+v", got)
	}

	got, err = r.Read(context.Background(), dk(2), builder.CPU, loads.load(shop.ProductSpecs{Title: "Ryzen 5 7600"}, nil), allowWith(true, &allows))
	if err != nil || got.Specs.Socket != "AM5" {
		t.Fatalf("title-only Read = %+v, %v", got, err)
	}
	if row, ok := store.row(dk(2), builder.CPU); !ok || row.Title != "Ryzen 5 7600" || row.FieldSources["socket"] != "parsed" || row.FieldSources["powerWatts"] != "table" {
		t.Errorf("title-only fields were not saved: %+v", row)
	}

	chat.reply = `{"matchesCategory":false}`
	got, err = r.Read(context.Background(), dk(3), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.MatchesCategory {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	if row, ok := store.row(dk(3), builder.CPU); !ok || row.MatchesCategory {
		t.Errorf("non-matching read saved = %+v, %v", row, ok)
	}
}

func TestReadCollapsesConcurrentReads(t *testing.T) {
	const readers = 5
	chat := &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`, started: make(chan struct{}, 1), release: make(chan struct{})}
	store := newMemStore()
	r := newTestReader(chat, store)
	joined := make(chan struct{}, readers)
	r.onWait = func() { joined <- struct{}{} }
	var loads counter
	var allows atomic.Int32
	results := make([]Result, readers)
	errs := make([]error, readers)
	var wg sync.WaitGroup
	for i := range readers {
		wg.Go(func() {
			results[i], errs[i] = r.Read(context.Background(), dk(9), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
		})
	}
	for range readers - 1 { // every reader but the leader joins the flight
		<-joined
	}
	<-chat.started
	close(chat.release)
	wg.Wait()
	if chat.calls.Load() != 1 || allows.Load() != 1 || loads.n.Load() != 1 {
		t.Errorf("chat %d allow %d load %d, want 1 each", chat.calls.Load(), allows.Load(), loads.n.Load())
	}
	for i := range readers {
		if errs[i] != nil || !reflect.DeepEqual(results[i], results[0]) {
			t.Errorf("reader %d = %+v, %v; reader 0 = %+v", i, results[i], errs[i], results[0])
		}
	}
	if results[0].Specs.Socket != "AM5" {
		t.Errorf("result = %+v", results[0])
	}
}

func TestReadMapsFailures(t *testing.T) {
	ctx := context.Background()
	store := newMemStore()

	chat := &fakeChat{reply: `{"socket":"AM5"}`}
	var loads counter
	var allows atomic.Int32
	_, err := newTestReader(chat, store).Read(ctx, dk(1), builder.CPU, loads.load(shop.ProductSpecs{}, errors.New("boom")), allowWith(true, &allows))
	if !errors.Is(err, ErrSourceUnavailable) || allows.Load() != 0 || chat.calls.Load() != 0 {
		t.Errorf("load failure: err %v, allow %d, chat %d", err, allows.Load(), chat.calls.Load())
	}

	_, err = newTestReader(chat, store).Read(ctx, dk(1), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(false, &allows))
	if !errors.Is(err, ErrRateLimited) || chat.calls.Load() != 0 {
		t.Errorf("rate limit: err %v, chat %d", err, chat.calls.Load())
	}

	failing := &fakeChat{err: llm.ErrUnavailable}
	_, err = newTestReader(failing, store).Read(ctx, dk(1), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("chat failure: err %v", err)
	}

	garbled := &fakeChat{reply: "I cannot help with that"}
	_, err = newTestReader(garbled, store).Read(ctx, dk(1), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("unparsable reply: err %v", err)
	}
	if row, ok := store.row(dk(1), builder.CPU); !ok || row.Specs.Socket != "AM5" || row.FieldSources["socket"] != "parsed" || row.Specs.PowerWatts != 0 {
		t.Errorf("expected only the Go-parsed socket to survive failed reads: %+v", row)
	}
}

func TestReadKeepsResultWhenCallerLeaves(t *testing.T) {
	chat := &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`, started: make(chan struct{}, 1), release: make(chan struct{})}
	store := newMemStore()
	store.saved = make(chan Cached, 1)
	r := newTestReader(chat, store)
	ctx, cancel := context.WithCancel(context.Background())
	var loads counter
	var allows atomic.Int32
	done := make(chan error, 1)
	go func() {
		_, err := r.Read(ctx, dk(5), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
		done <- err
	}()
	<-chat.started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Read err = %v, want context.Canceled", err)
	}
	close(chat.release)
	if row := <-store.saved; row.Specs.Socket != "AM5" || row.Ref != dk(5) {
		t.Errorf("saved %+v", row)
	}
}

// Storage has fields now (drive type, capacity), so it is read like any part.
func TestStorageIsRead(t *testing.T) {
	chat := &fakeChat{reply: `{"driveType":"NVME","capacityGB":1000}`}
	store := newMemStore()
	var loads counter
	var allows atomic.Int32
	got, err := newTestReader(chat, store).Read(context.Background(), dk(1), builder.Storage, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.Specs.DriveType != "NVME" || got.Specs.CapacityGB != 1000 {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	if chat.calls.Load() != 1 || store.saveCount() != 1 {
		t.Error("storage read did not call the model once and store the result")
	}
}

func TestLive(t *testing.T) {
	if os.Getenv("OPENAI_LIVE") != "1" {
		t.Skip("set OPENAI_LIVE=1 with OPENAI_BASE_URL, OPENAI_API_KEY, OPENAI_MODEL and optionally OPENAI_PROXY_URL to run")
	}
	client, err := llm.New(llm.Options{
		BaseURL:  os.Getenv("OPENAI_BASE_URL"),
		APIKey:   os.Getenv("OPENAI_API_KEY"),
		Model:    os.Getenv("OPENAI_MODEL"),
		ProxyURL: os.Getenv("OPENAI_PROXY_URL"),
	})
	if err != nil {
		t.Fatal("llm settings rejected") // the error could echo a setting
	}
	table := shop.ProductSpecs{
		Title: "پردازنده ای ام دی مدل Ryzen 5 7600 / AMD Ryzen 5 7600 Processor",
		Rows: []shop.SpecRow{
			{Group: "مشخصات کلی", Title: "سری پردازنده", Value: "Ryzen 5"},
			{Group: "مشخصات کلی", Title: "سوکت", Value: "AM5"},
			{Group: "مشخصات کلی", Title: "تعداد هسته", Value: "6"},
			{Group: "مشخصات کلی", Title: "فرکانس پایه", Value: "3.8 گیگاهرتز"},
			{Group: "مشخصات کلی", Title: "توان طراحی حرارتی (TDP)", Value: "65 وات"},
			{Group: "مشخصات کلی", Title: "حداکثر توان مصرفی (PPT)", Value: "88 وات"},
			{Group: "حافظه", Title: "نوع حافظه پشتیبانی شده", Value: "DDR5"},
		},
	}
	r := NewReader(Options{Chat: client, Model: client.Model()})
	got, err := r.Read(context.Background(), dk(1), builder.CPU,
		func(context.Context) (shop.ProductSpecs, error) { return table, nil }, func() bool { return true })
	if err != nil {
		t.Fatalf("Read: %v", err) // llm errors never carry the key or URL
	}
	if got.Specs.Socket != "AM5" || got.Specs.PowerWatts != 88 {
		t.Errorf("Read = %+v, want Socket AM5 and PowerWatts 88", got)
	}
}

// rateLimitedLeader starts a leader whose load blocks on a gate and whose
// allow returns false, then a waiter (allow returns waiterAllow) that is
// guaranteed to join the leader's flight before the gate opens.
func rateLimitedLeader(t *testing.T, waiterAllow bool) (leaderErr, waiterErr error, waiter Result, chat *fakeChat, loads, waiterAllows int32) {
	t.Helper()
	chat = &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`}
	r := newTestReader(chat, newMemStore())
	joined := make(chan struct{}, 4)
	r.onWait = func() { joined <- struct{}{} }
	loading := make(chan struct{})
	gate := make(chan struct{})
	var loadCount atomic.Int32
	load := func(context.Context) (shop.ProductSpecs, error) {
		if loadCount.Add(1) == 1 {
			close(loading)
			<-gate
		}
		return ryzenSpecs, nil
	}
	var leaderAllows, wAllows atomic.Int32
	leaderDone := make(chan error, 1)
	go func() {
		_, err := r.Read(context.Background(), dk(3), builder.CPU, load, allowWith(false, &leaderAllows))
		leaderDone <- err
	}()
	<-loading
	waiterDone := make(chan struct{})
	go func() {
		waiter, waiterErr = r.Read(context.Background(), dk(3), builder.CPU, load, allowWith(waiterAllow, &wAllows))
		close(waiterDone)
	}()
	<-joined
	close(gate)
	leaderErr = <-leaderDone
	<-waiterDone
	if leaderAllows.Load() != 1 {
		t.Errorf("leader allow called %d times", leaderAllows.Load())
	}
	return leaderErr, waiterErr, waiter, chat, loadCount.Load(), wAllows.Load()
}

func TestReadWaiterRetriesAfterLeaderRateLimited(t *testing.T) {
	leaderErr, waiterErr, waiter, chat, loads, waiterAllows := rateLimitedLeader(t, true)
	if !errors.Is(leaderErr, ErrRateLimited) {
		t.Errorf("leader err = %v, want ErrRateLimited", leaderErr)
	}
	if waiterErr != nil || waiter.Specs.Socket != "AM5" || waiter.Specs.PowerWatts != 88 {
		t.Errorf("waiter = %+v, %v", waiter, waiterErr)
	}
	if chat.calls.Load() != 1 || waiterAllows != 1 || loads != 1 {
		t.Errorf("chat %d, waiter allow %d, load %d; want 1 each", chat.calls.Load(), waiterAllows, loads)
	}
}

func TestReadWaiterRetriesOnlyOnce(t *testing.T) {
	leaderErr, waiterErr, _, chat, loads, waiterAllows := rateLimitedLeader(t, false)
	if !errors.Is(leaderErr, ErrRateLimited) || !errors.Is(waiterErr, ErrRateLimited) {
		t.Errorf("leader err %v, waiter err %v; want ErrRateLimited", leaderErr, waiterErr)
	}
	if chat.calls.Load() != 0 || waiterAllows != 1 || loads != 1 {
		t.Errorf("chat %d, waiter allow %d, load %d; want 0, 1, 1", chat.calls.Load(), waiterAllows, loads)
	}
}

// slowStore blocks SaveSpecRead until release is closed and, with
// hangLookup, blocks CachedSpecRead until its context ends.
type slowStore struct {
	*memStore
	saving     chan struct{} // receives when a save starts
	release    chan struct{}
	hangLookup bool
}

func (s *slowStore) CachedSpecRead(ctx context.Context, id shop.Ref, c builder.Category) (Cached, bool, error) {
	if s.hangLookup {
		<-ctx.Done()
		return Cached{}, false, ctx.Err()
	}
	return s.memStore.CachedSpecRead(ctx, id, c)
}

func (s *slowStore) SaveSpecRead(ctx context.Context, read Cached) error {
	s.saving <- struct{}{}
	<-s.release
	return s.memStore.SaveSpecRead(ctx, read)
}

func TestReadDoesNotWaitForSave(t *testing.T) {
	chat := &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`}
	store := &slowStore{memStore: newMemStore(), saving: make(chan struct{}, 1), release: make(chan struct{})}
	store.saved = make(chan Cached, 1)
	r := newTestReader(chat, store)
	var loads counter
	var allows atomic.Int32
	got, err := r.Read(context.Background(), dk(4), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.Specs.Socket != "AM5" {
		t.Fatalf("Read = %+v, %v", got, err)
	}
	<-store.saving // the save is still blocked
	// A newcomer during the save joins the finished flight, not a new read.
	got, err = r.Read(context.Background(), dk(4), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.Specs.Socket != "AM5" || chat.calls.Load() != 1 || allows.Load() != 1 || loads.n.Load() != 1 {
		t.Errorf("second Read = %+v, %v; chat %d allow %d load %d", got, err, chat.calls.Load(), allows.Load(), loads.n.Load())
	}
	close(store.release)
	if row := <-store.saved; row.Ref != dk(4) {
		t.Errorf("saved %+v", row)
	}
}

func TestReadBoundsCacheLookup(t *testing.T) {
	chat := &fakeChat{reply: `{"socket":"AM5","powerWatts":88}`}
	store := &slowStore{memStore: newMemStore(), saving: make(chan struct{}, 1), release: make(chan struct{}), hangLookup: true}
	close(store.release)
	r := newTestReader(chat, store)
	r.cacheTimeout = 10 * time.Millisecond
	var loads counter
	var allows atomic.Int32
	got, err := r.Read(context.Background(), dk(6), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.Cached || got.Specs.Socket != "AM5" || chat.calls.Load() != 1 {
		t.Errorf("Read = %+v, %v; chat %d", got, err, chat.calls.Load())
	}
}

type panicChat struct{ calls atomic.Int32 }

func (p *panicChat) Chat(context.Context, []llm.Message) (string, error) {
	if p.calls.Add(1) == 1 {
		panic("boom")
	}
	return `{"socket":"AM5"}`, nil
}

func TestReadRecoversFromPanic(t *testing.T) {
	chat := &panicChat{}
	store := newMemStore()
	r := newTestReader(chat, store)
	var loads counter
	var allows atomic.Int32
	_, err := r.Read(context.Background(), dk(8), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if store.saveCount() != 0 {
		t.Error("panicked read was saved")
	}
	got, err := r.Read(context.Background(), dk(8), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || got.Specs.Socket != "AM5" || chat.calls.Load() != 2 {
		t.Errorf("Read after panic = %+v, %v; chat %d", got, err, chat.calls.Load())
	}
}

// A CPU read also says whether it has integrated graphics, so a build
// without a graphics card can be checked; it is not an AI field.
func TestCPUReadsIntegratedGraphics(t *testing.T) {
	if sys := Prompt(builder.CPU, ryzenSpecs, nil)[0].Content; !strings.Contains(sys, `"integratedGraphics"`) {
		t.Fatalf("cpu prompt lacks integratedGraphics:\n%s", sys)
	}
	if sys := Prompt(builder.Motherboard, ryzenSpecs, nil)[0].Content; strings.Contains(sys, "integratedGraphics") {
		t.Fatal("motherboard prompt asks integratedGraphics")
	}
	for reply, want := range map[string]*bool{
		`{"socket":"AM5","integratedGraphics":true}`:    boolPtr(true),
		`{"socket":"AM5","integratedGraphics":"false"}`: boolPtr(false),
		`{"socket":"AM5","integratedGraphics":null}`:    nil,
		`{"socket":"AM5"}`:                              nil,
	} {
		got, err := Parse(builder.CPU, reply)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.Specs.IntegratedGraphics, want) || !reflect.DeepEqual(got.AIFields, []string{"socket"}) {
			t.Errorf("%s: %+v", reply, got)
		}
	}
	if got, _ := Parse(builder.Motherboard, `{"socket":"AM5","integratedGraphics":true}`); got.Specs.IntegratedGraphics != nil {
		t.Error("motherboard kept integratedGraphics")
	}
	if ParserVersion < 2 {
		t.Error("cached reads without integratedGraphics must be read again")
	}
}

func boolPtr(b bool) *bool { return &b }

func TestReadsMemoryBoardAndDriveCounts(t *testing.T) {
	for cat, keys := range map[builder.Category][]string{
		builder.Memory:      {`"stickGB"`, `"sticks"`},
		builder.Motherboard: {`"memorySlots"`, `"m2Slots"`},
		builder.Storage:     {`"driveType"`, `"capacityGB"`},
	} {
		sys := Prompt(cat, ryzenSpecs, nil)[0].Content
		for _, key := range keys {
			if !strings.Contains(sys, key) {
				t.Errorf("%s prompt lacks %s", cat, key)
			}
		}
	}
	mem, _ := Parse(builder.Memory, `{"memory":"DDR4","stickGB":"8GB","sticks":2}`)
	if mem.Specs.StickGB != 8 || mem.Specs.Sticks != 2 || len(mem.AIFields) != 3 {
		t.Fatalf("memory %+v", mem)
	}
	board, _ := Parse(builder.Motherboard, `{"memorySlots":"۴","m2Slots":2}`)
	if board.Specs.MemorySlots != 4 || board.Specs.M2Slots != 2 {
		t.Fatalf("board %+v", board.Specs)
	}
	drive, _ := Parse(builder.Storage, `{"driveType":"nvme","capacityGB":"1,000"}`)
	if drive.Specs.DriveType != "NVME" || drive.Specs.CapacityGB != 1000 {
		t.Fatalf("drive %+v", drive.Specs)
	}
	bad, _ := Parse(builder.Storage, `{"driveType":"USB stick","capacityGB":1}`)
	if bad.Specs.DriveType != "" || bad.Specs.CapacityGB != 0 {
		t.Fatalf("bad drive kept %+v", bad.Specs)
	}
	if ParserVersion < 3 {
		t.Fatalf("ParserVersion %d: stored reads lack the new fields", ParserVersion)
	}
}

func TestReadSkipsAIWhenTableIsParsed(t *testing.T) {
	table := shop.ProductSpecs{Rows: []shop.SpecRow{{Title: "سازگار با سوکت‌های", Value: "AM5 / LGA 1700"}}}
	for _, allow := range []bool{true, false} {
		t.Run(map[bool]string{true: "budget available", false: "rate limited"}[allow], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			chat := &fakeChat{}
			store := newMemStore()
			store.saved = make(chan Cached, 1)
			var loads counter
			var allows atomic.Int32
			reader := newTestReader(chat, store)
			got, err := reader.Read(ctx, dk(1), builder.Cooler, loads.load(table, nil), allowWith(allow, &allows))
			if err != nil || !got.MatchesCategory || !reflect.DeepEqual(got.Specs.Sockets, []string{"AM5", "LGA1700"}) ||
				got.AIFields != nil || chat.calls.Load() != 0 || allows.Load() != 0 {
				t.Fatalf("read = %+v, %v; chat %d, allow %d", got, err, chat.calls.Load(), allows.Load())
			}
			select {
			case row := <-store.saved:
				if row.Model != "go" || row.ParserVersion != 4 || row.AIFields != nil || !reflect.DeepEqual(row.Specs, got.Specs) {
					t.Fatalf("cached %+v", row)
				}
			case <-ctx.Done():
				t.Fatal("Go read was not cached")
			}
			// PostgreSQL stores a nil field list as an empty array.
			store.mu.Lock()
			key := storeKey(dk(1), builder.Cooler)
			row := store.rows[key]
			row.AIFields = []string{}
			store.rows[key] = row
			store.mu.Unlock()
			got, err = reader.Read(ctx, dk(1), builder.Cooler, loads.load(table, nil), allowWith(allow, &allows))
			if err != nil || !got.Cached || got.AIFields != nil || loads.n.Load() != 1 {
				t.Fatalf("cache read = %+v, %v; loads %d", got, err, loads.n.Load())
			}
		})
	}
}

func TestReadAsksAIOnlyForMissingFields(t *testing.T) {
	table := shop.ProductSpecs{Rows: []shop.SpecRow{
		{Title: "سوکت پردازنده", Value: "AM5"},
		{Title: "نوع حافظه قابل پشتیبانی", Value: "DDR5"},
	}}
	chat := &fakeChat{
		reply:    `{"socket":"LGA1700","memory":"DDR4","formFactor":"ATX","memorySlots":4,"m2Slots":2}`,
		messages: make(chan []llm.Message, 1),
	}
	var loads counter
	var allows atomic.Int32
	got, err := newTestReader(chat, nil).Read(context.Background(), dk(1), builder.Motherboard, loads.load(table, nil), allowWith(true, &allows))
	want := builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "ATX", MemorySlots: 4, M2Slots: 2}
	wantAI := []string{"formFactor", "memorySlots", "m2Slots"}
	if err != nil || !got.MatchesCategory || !reflect.DeepEqual(got.Specs, want) ||
		!reflect.DeepEqual(got.AIFields, wantAI) || chat.calls.Load() != 1 || allows.Load() != 1 {
		t.Fatalf("read = %+v, %v; chat %d, allow %d", got, err, chat.calls.Load(), allows.Load())
	}
	system := (<-chat.messages)[0].Content
	for _, key := range wantAI {
		if !strings.Contains(system, `"`+key+`"`) {
			t.Errorf("prompt lacks %s: %s", key, system)
		}
	}
	for _, key := range []string{"socket", "memory"} {
		if strings.Contains(system, `"`+key+`"`) {
			t.Errorf("prompt asks for parsed %s: %s", key, system)
		}
	}
}

func TestReadDropsParsedFieldsOnMismatch(t *testing.T) {
	chat := &fakeChat{reply: `{"matchesCategory":false}`}
	var loads counter
	var allows atomic.Int32
	got, err := newTestReader(chat, nil).Read(context.Background(), dk(1), builder.CPU, loads.load(ryzenSpecs, nil), allowWith(true, &allows))
	if err != nil || !reflect.DeepEqual(got, Result{MatchesCategory: false}) {
		t.Fatalf("mismatch = %+v, %v", got, err)
	}
}

func TestReadRereadsVersion3Cache(t *testing.T) {
	store := newMemStore()
	store.rows[storeKey(dk(1), builder.Cooler)] = Cached{Ref: dk(1), Category: builder.Cooler, Specs: builder.Specs{Sockets: []string{"AM4"}},
		AIFields: []string{"sockets"}, MatchesCategory: true, ParserVersion: 3, ReadAt: testNow}
	table := shop.ProductSpecs{Rows: []shop.SpecRow{{Title: "Supported sockets", Value: "AM5"}}}
	var loads counter
	got, err := newTestReader(nil, store).Read(context.Background(), dk(1), builder.Cooler, loads.load(table, nil), func() bool { return false })
	if err != nil || got.Cached || !reflect.DeepEqual(got.Specs.Sockets, []string{"AM5"}) || loads.n.Load() != 1 {
		t.Fatalf("read = %+v, %v; loads %d", got, err, loads.n.Load())
	}
}

func TestPromptCanRequestIntegratedGraphicsAlone(t *testing.T) {
	system := Prompt(builder.CPU, ryzenSpecs, []string{"integratedGraphics"})[0].Content
	if !strings.Contains(system, `"integratedGraphics"`) || strings.Contains(system, `"socket"`) || strings.Contains(system, `"powerWatts"`) {
		t.Fatalf("unexpected prompt: %s", system)
	}
	system = Prompt(builder.CPU, ryzenSpecs, []string{"powerWatts"})[0].Content
	if !strings.Contains(system, `"powerWatts"`) || strings.Contains(system, `"integratedGraphics"`) {
		t.Fatalf("unexpected prompt: %s", system)
	}
}

func TestStoredFieldsAreReusedWhenFillingGaps(t *testing.T) {
	store := newMemStore()
	store.rows[storeKey(dk(19), builder.CPU)] = Cached{
		Ref: dk(19), Category: builder.CPU, Specs: builder.Specs{Socket: "AM5"},
		MatchesCategory: true, ParserVersion: ParserVersion, ReadAt: testNow.AddDate(-1, 0, 0),
	}
	chat := &fakeChat{
		reply:    `{"socket":"LGA1700","powerWatts":88,"integratedGraphics":true}`,
		messages: make(chan []llm.Message, 1),
	}
	var loads counter
	var allows atomic.Int32
	got, err := newTestReader(chat, store).Read(context.Background(), dk(19), builder.CPU,
		loads.load(shop.ProductSpecs{Rows: []shop.SpecRow{{Title: "Cores", Value: "6"}}}, nil), allowWith(true, &allows))
	if err != nil || got.Specs.Socket != "AM5" || got.Specs.PowerWatts != 88 {
		t.Fatalf("read = %+v, %v", got, err)
	}
	if prompt := (<-chat.messages)[0].Content; strings.Contains(prompt, `"socket"`) {
		t.Fatalf("prompt asks for an already stored field: %s", prompt)
	}
}

func dk(n int) shop.Ref { return shop.Ref{Shop: "digikala", ID: strconv.Itoa(n)} }

func TestParseReadsMakerModelAndPromptAsksForIt(t *testing.T) {
	res, err := Parse(builder.Graphics, `{"matchesCategory": true, "powerWatts": 160, "makerModel": " MSI GeForce RTX 4060 Ti Gaming X Slim 16G "}`)
	if err != nil || res.MakerModel != "MSI GeForce RTX 4060 Ti Gaming X Slim 16G" {
		t.Fatalf("%+v %v", res, err)
	}
	if sys := PromptWithMaker(builder.Graphics, shop.ProductSpecs{Title: "x"}, nil, true)[0].Content; !strings.Contains(sys, `"makerModel"`) {
		t.Fatal("maker model not requested")
	}
	if sys := Prompt(builder.Graphics, shop.ProductSpecs{Title: "x"}, nil)[0].Content; strings.Contains(sys, "makerModel") {
		t.Fatal("maker model requested without need")
	}
}
