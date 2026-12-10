package specverify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/specsource"
)

func fields(kv ...string) map[string]FieldReport {
	out := map[string]FieldReport{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "confirmed" && kv[i+1] != "not_found" {
			panic("fields: unknown status " + kv[i+1])
		}
		out[kv[i]] = FieldReport{Status: kv[i+1]}
	}
	return out
}

func different(raw string) FieldReport {
	return FieldReport{Status: "different", Value: json.RawMessage(raw)}
}

const msiURL = "https://www.msi.com/board"

var fetchedMSI = map[string]bool{msiURL: true}

func boardCandidate() Candidate {
	return Candidate{ProductID: 77, Category: builder.Motherboard, Title: "MSI B650",
		Specs: builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "ATX"}}
}

func boardReport() Report {
	return Report{Identity: "confirmed", Manufacturer: " MSI ", Model: " B650 Tomahawk ", SourceURL: msiURL,
		Fields: fields("socket", "confirmed", "memory", "confirmed", "formFactor", "confirmed")}
}

func TestDecide(t *testing.T) {
	yes := true
	cpu := Candidate{ProductID: 5, Category: builder.CPU, Title: "Ryzen",
		Specs: builder.Specs{Socket: "AM5", PowerWatts: 88}}
	cpuReport := func(igpu FieldReport, have bool) Report {
		f := fields("socket", "confirmed", "powerWatts", "confirmed")
		if have {
			f["integratedGraphics"] = igpu
		}
		return Report{Identity: "confirmed", Manufacturer: "AMD", Model: "Ryzen 5 7600", SourceURL: msiURL, Fields: f}
	}
	tests := []struct {
		name  string
		c     Candidate
		r     Report
		learn bool
		check func(t *testing.T, p catalog.Part)
	}{
		{"confirmed board", boardCandidate(), boardReport(), true, func(t *testing.T, p catalog.Part) {
			if p.ID != "dk-77" || p.Origin != catalog.OriginLearned || p.DigikalaProductID != 77 || p.SourceURL != msiURL ||
				p.Manufacturer != "MSI" || p.Model != "B650 Tomahawk" || p.Category != builder.Motherboard {
				t.Fatalf("part = %+v", p)
			}
			if p.Specs.Socket != "AM5" || p.Specs.Memory != "DDR5" || p.Specs.FormFactor != "ATX" {
				t.Fatalf("specs = %+v", p.Specs)
			}
		}},
		{"different socket", boardCandidate(), func() Report {
			r := boardReport()
			r.Fields["socket"] = different(`"LGA 1700"`)
			return r
		}(), true, func(t *testing.T, p catalog.Part) {
			if p.Specs.Socket != "LGA1700" {
				t.Fatalf("socket = %q", p.Specs.Socket)
			}
		}},
		{"different invalid value", boardCandidate(), func() Report {
			r := boardReport()
			r.Fields["socket"] = different(`"banana"`)
			return r
		}(), false, nil},
		{"different wrong type", boardCandidate(), func() Report {
			r := boardReport()
			r.Fields["socket"] = different(`["AM5"]`)
			return r
		}(), false, nil},
		{"not found field", boardCandidate(), func() Report {
			r := boardReport()
			r.Fields["memory"] = FieldReport{Status: "not_found"}
			return r
		}(), false, nil},
		{"missing field", boardCandidate(), func() Report {
			r := boardReport()
			delete(r.Fields, "memory")
			return r
		}(), false, nil},
		{"confirmed but candidate empty", Candidate{ProductID: 77, Category: builder.Motherboard, Specs: builder.Specs{Socket: "AM5", Memory: "DDR5"}}, boardReport(), false, nil},
		{"identity different", boardCandidate(), func() Report { r := boardReport(); r.Identity = "different"; return r }(), false, nil},
		{"identity not found", boardCandidate(), func() Report { r := boardReport(); r.Identity = "not_found"; return r }(), false, nil},
		{"blank model", boardCandidate(), func() Report { r := boardReport(); r.Model = "  "; return r }(), false, nil},
		{"long manufacturer", boardCandidate(), func() Report { r := boardReport(); r.Manufacturer = strings.Repeat("a", 81); return r }(), false, nil},
		{"storage identity only", Candidate{ProductID: 9, Category: builder.Storage, Title: "SSD"},
			Report{Identity: "confirmed", Manufacturer: "WD", Model: "SN850X", SourceURL: msiURL}, true, func(t *testing.T, p catalog.Part) {
				if p.ID != "dk-9" || len(builder.PresentFields(p.Specs)) != 0 {
					t.Fatalf("part = %+v", p)
				}
			}},
		{"cpu missing integratedGraphics", cpu, cpuReport(FieldReport{}, false), false, nil},
		{"cpu integratedGraphics not found", cpu, cpuReport(FieldReport{Status: "not_found"}, true), false, nil},
		{"cpu integratedGraphics confirmed without candidate value", cpu, cpuReport(FieldReport{Status: "confirmed"}, true), false, nil},
		{"cpu integratedGraphics confirmed", Candidate{ProductID: 5, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: &yes}},
			cpuReport(FieldReport{Status: "confirmed"}, true), true, func(t *testing.T, p catalog.Part) {
				if p.Specs.IntegratedGraphics == nil || !*p.Specs.IntegratedGraphics {
					t.Fatalf("specs = %+v", p.Specs)
				}
			}},
		{"cpu integratedGraphics different false", Candidate{ProductID: 5, Category: builder.CPU, Specs: builder.Specs{Socket: "AM5", PowerWatts: 88, IntegratedGraphics: &yes}},
			cpuReport(different(`false`), true), true, func(t *testing.T, p catalog.Part) {
				if p.Specs.IntegratedGraphics == nil || *p.Specs.IntegratedGraphics {
					t.Fatalf("specs = %+v", p.Specs)
				}
			}},
		{"cpu integratedGraphics different not bool", cpu, cpuReport(different(`"yes"`), true), false, nil},
		{"cpu watts different", cpu, func() Report {
			r := cpuReport(different(`false`), true)
			r.Fields["powerWatts"] = different(`142`)
			return r
		}(), true, func(t *testing.T, p catalog.Part) {
			if p.Specs.PowerWatts != 142 || p.Specs.IntegratedGraphics == nil || *p.Specs.IntegratedGraphics {
				t.Fatalf("specs = %+v", p.Specs)
			}
		}},
		{"cpu watts string rejected", cpu, func() Report {
			r := cpuReport(different(`false`), true)
			r.Fields["powerWatts"] = different(`"142"`)
			return r
		}(), false, nil},
		{"extra fields dropped", Candidate{ProductID: 3, Category: builder.Memory, Specs: builder.Specs{Memory: "DDR5", PowerWatts: 4}},
			Report{Identity: "confirmed", Manufacturer: "Kingston", Model: "Fury", SourceURL: msiURL, Fields: fields("memory", "confirmed")},
			true, func(t *testing.T, p catalog.Part) {
				if p.Specs.PowerWatts != 0 || p.Specs.Memory != "DDR5" {
					t.Fatalf("specs = %+v", p.Specs)
				}
			}},
		{"case list partly unknown", Candidate{ProductID: 4, Category: builder.Case, Specs: builder.Specs{FormFactors: []string{"ATX"}}},
			Report{Identity: "confirmed", Manufacturer: "NZXT", Model: "H5", SourceURL: msiURL, Fields: map[string]FieldReport{"formFactors": different(`["ATX","banana"]`)}},
			false, nil},
		{"case list different", Candidate{ProductID: 4, Category: builder.Case, Specs: builder.Specs{FormFactors: []string{"ATX"}}},
			Report{Identity: "confirmed", Manufacturer: "NZXT", Model: "H5", SourceURL: msiURL, Fields: map[string]FieldReport{"formFactors": different(`["ATX","mATX"]`)}},
			true, func(t *testing.T, p catalog.Part) {
				if !slices.Equal(p.Specs.FormFactors, []string{"ATX", "MATX"}) {
					t.Fatalf("specs = %+v", p.Specs)
				}
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, ok := Decide(tt.c, tt.r, fetchedMSI)
			if ok != tt.learn {
				t.Fatalf("learned = %v, want %v (part %+v)", ok, tt.learn, p)
			}
			if ok && tt.check != nil {
				tt.check(t, p)
			}
		})
	}
}

func TestDecideRequiresFetchedSource(t *testing.T) {
	r := boardReport()
	r.SourceURL = "https://www.msi.com/other"
	if _, ok := Decide(boardCandidate(), r, fetchedMSI); ok {
		t.Fatal("learned from a page never fetched")
	}
	r.SourceURL = ""
	if _, ok := Decide(boardCandidate(), r, map[string]bool{"": true}); ok {
		t.Fatal("learned with empty source")
	}
}

type fakeChat struct {
	mu       sync.Mutex
	replies  []llm.Reply
	always   *llm.Reply
	requests [][]llm.Message
	tools    [][]llm.Tool
	calls    int
}

func (f *fakeChat) Converse(_ context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.requests = append(f.requests, slices.Clone(messages))
	f.tools = append(f.tools, slices.Clone(tools))
	if f.always != nil {
		return *f.always, nil
	}
	if len(f.replies) == 0 {
		return llm.Reply{}, errors.New("no scripted reply")
	}
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

type fakePages struct {
	fetched []string
	page    specsource.Page
	err     error
}

func (f *fakePages) FetchPage(_ context.Context, url string) (specsource.Page, error) {
	f.fetched = append(f.fetched, url)
	if f.err != nil {
		return specsource.Page{}, f.err
	}
	return f.page, nil
}
func (f *fakePages) SearchWikipedia(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakePages) ReadWikipedia(context.Context, string) (specsource.Page, error) {
	return specsource.Page{}, specsource.ErrUnavailable
}

func always() bool { return true }

const finalJSON = `Here: {"identity":"confirmed","manufacturer":"MSI","model":"B650 Tomahawk","sourceUrl":"https://www.msi.com/board","fields":{"socket":{"status":"confirmed"},"memory":{"status":"confirmed"},"formFactor":{"status":"confirmed"}}}`

func TestVerifyRunsTools(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "fetch_spec_page", Arguments: `{"url":"https://www.msi.com/board"}`}}},
		{Content: finalJSON},
	}}
	pages := &fakePages{page: specsource.Page{URL: msiURL, Title: "B650", Text: "Socket AM5 DDR5 ATX"}}
	part, ok, err := NewVerifier(chat, pages).Verify(context.Background(), boardCandidate(), always)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if part.SourceURL != msiURL || part.ID != "dk-77" {
		t.Fatalf("part = %+v", part)
	}
	if !slices.Equal(pages.fetched, []string{msiURL}) {
		t.Fatalf("fetched = %v", pages.fetched)
	}
	first := chat.requests[0]
	if !strings.HasPrefix(first[0].Content, "Step: verify\n") || first[0].Role != "system" {
		t.Fatalf("system prompt = %q", first[0].Content)
	}
	second := chat.requests[1]
	n := len(second)
	if second[n-2].Role != "assistant" || len(second[n-2].ToolCalls) != 1 {
		t.Fatalf("assistant echo missing: %+v", second[n-2])
	}
	tool := second[n-1]
	if tool.Role != "tool" || tool.ToolCallID != "c1" || !strings.Contains(tool.Content, "Socket AM5 DDR5 ATX") ||
		!strings.Contains(tool.Content, "URL: "+msiURL) || !strings.Contains(tool.Content, "Title: B650") {
		t.Fatalf("tool message = %+v", tool)
	}
}

func TestVerifyRejectsUnfetchedSource(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{{Content: finalJSON}}}
	_, ok, err := NewVerifier(chat, &fakePages{}).Verify(context.Background(), boardCandidate(), always)
	if err != nil || ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestVerifyToolErrorsAreShort(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "fetch_spec_page", Arguments: `{"url":"https://evil.example/"}`}}},
		{Content: "no"},
	}}
	pages := &fakePages{err: specsource.ErrNotAllowed}
	_, ok, _ := NewVerifier(chat, pages).Verify(context.Background(), boardCandidate(), always)
	if ok {
		t.Fatal("learned")
	}
	got := chat.requests[1][len(chat.requests[1])-1].Content
	if got != "not allowed" {
		t.Fatalf("tool result = %q", got)
	}
}

func toolNames(tools []llm.Tool) []string {
	var names []string
	for _, tl := range tools {
		names = append(names, tl.Name)
	}
	return names
}

func TestVerifyOffersWikipediaOnlyForCPUAndGraphics(t *testing.T) {
	for cat, want := range map[builder.Category][]string{
		builder.Cooler:   {"fetch_spec_page"},
		builder.Graphics: {"fetch_spec_page", "search_wikipedia", "read_wikipedia"},
		builder.CPU:      {"fetch_spec_page", "search_wikipedia", "read_wikipedia"},
	} {
		chat := &fakeChat{replies: []llm.Reply{{Content: "nothing"}}}
		_, _, _ = NewVerifier(chat, &fakePages{}).Verify(context.Background(), Candidate{ProductID: 1, Category: cat, Title: "x"}, always)
		if got := toolNames(chat.tools[0]); !slices.Equal(got, want) {
			t.Fatalf("%s tools = %v, want %v", cat, got, want)
		}
	}
}

func TestVerifyStopsAtToolLimit(t *testing.T) {
	call := llm.Reply{ToolCalls: []llm.ToolCall{{ID: "c", Name: "fetch_spec_page", Arguments: `{"url":"https://www.msi.com/board"}`}}}
	chat := &fakeChat{always: &call}
	pages := &fakePages{page: specsource.Page{URL: msiURL, Text: "x"}}
	_, ok, err := NewVerifier(chat, pages).Verify(context.Background(), boardCandidate(), always)
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if len(pages.fetched) != 4 {
		t.Fatalf("fetches = %d, want 4", len(pages.fetched))
	}
	if chat.calls > 5 {
		t.Fatalf("AI turns = %d, want at most 5", chat.calls)
	}
}

func TestVerifyStopsWhenNotAllowed(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{{Content: finalJSON}}}
	_, ok, err := NewVerifier(chat, &fakePages{}).Verify(context.Background(), boardCandidate(), func() bool { return false })
	if ok || err != nil || chat.calls != 0 {
		t.Fatalf("ok=%v err=%v calls=%d", ok, err, chat.calls)
	}
}

type fakeStore struct {
	mu    sync.Mutex
	parts []catalog.Part
	ats   []time.Time
}

func (s *fakeStore) LearnPart(_ context.Context, p catalog.Part, at time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.parts = append(s.parts, p)
	s.ats = append(s.ats, at)
	return true, nil
}

func (s *fakeStore) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.parts)
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestQueueLearnsOnceAndDrops(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "fetch_spec_page", Arguments: `{"url":"https://www.msi.com/board"}`}}},
		{Content: finalJSON},
	}}
	pages := &fakePages{page: specsource.Page{URL: msiURL, Text: "x"}}
	store := &fakeStore{}
	at := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	q := NewQueue(NewVerifier(chat, pages), store, always, func() time.Time { return at })
	q.Learn(boardCandidate())
	q.Learn(boardCandidate())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { q.Run(ctx); close(done) }()
	waitFor(t, func() bool { return store.count() == 1 })
	time.Sleep(30 * time.Millisecond)
	cancel()
	<-done
	if store.count() != 1 {
		t.Fatalf("LearnPart calls = %d, want 1", store.count())
	}
	if !store.ats[0].Equal(at) || store.parts[0].LearnedAt == nil || !store.parts[0].LearnedAt.Equal(at) {
		t.Fatalf("learnedAt not set: %+v %v", store.parts[0].LearnedAt, store.ats[0])
	}
}

func TestQueueDoesNotBlockWhenFull(t *testing.T) {
	q := NewQueue(NewVerifier(&fakeChat{}, &fakePages{}), &fakeStore{}, always, time.Now)
	finished := make(chan struct{})
	go func() {
		for i := 0; i < 40; i++ {
			q.Learn(Candidate{ProductID: int64(i + 1), Category: builder.Storage, Title: "x"})
		}
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("Learn blocked")
	}
	// a candidate dropped because the queue was full is not marked seen, so it
	// can be queued again once there is room
	q.mu.Lock()
	seen := len(q.seen)
	q.mu.Unlock()
	if seen != 32 {
		t.Fatalf("seen = %d, want 32", seen)
	}
}

func TestVerifyNilAllowFailsClosed(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{{Content: finalJSON}}}
	_, ok, err := NewVerifier(chat, &fakePages{}).Verify(context.Background(), boardCandidate(), nil)
	if ok || err != nil || chat.calls != 0 {
		t.Fatalf("ok=%v err=%v calls=%d", ok, err, chat.calls)
	}
}

func TestVerifyFifthToolCallInTurnIsRefused(t *testing.T) {
	var calls []llm.ToolCall
	for i := 0; i < 5; i++ {
		calls = append(calls, llm.ToolCall{ID: fmt.Sprintf("c%d", i), Name: "fetch_spec_page", Arguments: `{"url":"https://www.msi.com/board"}`})
	}
	chat := &fakeChat{replies: []llm.Reply{{ToolCalls: calls}, {Content: "no"}}}
	pages := &fakePages{page: specsource.Page{URL: msiURL, Text: "x"}}
	_, _, _ = NewVerifier(chat, pages).Verify(context.Background(), boardCandidate(), always)
	if len(pages.fetched) != 4 {
		t.Fatalf("fetches = %d, want 4", len(pages.fetched))
	}
	req := chat.requests[1]
	if last := req[len(req)-1]; last.ToolCallID != "c4" || last.Content != "tool limit reached" {
		t.Fatalf("last tool message = %+v", last)
	}
}

func TestVerifyPageWithoutURLIsUnavailable(t *testing.T) {
	chat := &fakeChat{replies: []llm.Reply{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "fetch_spec_page", Arguments: `{"url":"https://www.msi.com/board"}`}}},
		{Content: "no"},
	}}
	pages := &fakePages{page: specsource.Page{Text: "x"}}
	_, _, _ = NewVerifier(chat, pages).Verify(context.Background(), boardCandidate(), always)
	if got := chat.requests[1][len(chat.requests[1])-1].Content; got != "unavailable" {
		t.Fatalf("tool result = %q", got)
	}
}

func cpuCandidateWithoutIGPU() Candidate {
	return Candidate{ProductID: 5, Category: builder.CPU, Title: "Ryzen 5 7600",
		Specs: builder.Specs{Socket: "AM5", PowerWatts: 65}}
}

func TestPromptNamesFieldsMissingFromTheReading(t *testing.T) {
	c := cpuCandidateWithoutIGPU()
	if got := userPrompt(c); !strings.Contains(got, "integratedGraphics: (not in the Digikala reading)") ||
		strings.Contains(got, "socket: (not in") || strings.Contains(got, "powerWatts: (not in") {
		t.Fatalf("user prompt = %q", got)
	}
	if got := systemPrompt(c); !strings.Contains(got, "lacks the field") || !strings.Contains(got, "confirmed only when the page states the same value") {
		t.Fatalf("system prompt = %q", got)
	}
}

func TestVerifyLearnsIntegratedGraphicsTheReadingLacked(t *testing.T) {
	final := `{"identity":"confirmed","manufacturer":"AMD","model":"Ryzen 5 7600","sourceUrl":"` + msiURL + `","fields":{"socket":{"status":"confirmed"},"powerWatts":{"status":"confirmed"},"integratedGraphics":{"status":"different","value":true}}}`
	chat := &fakeChat{replies: []llm.Reply{
		{ToolCalls: []llm.ToolCall{{ID: "c1", Name: "fetch_spec_page", Arguments: `{"url":"` + msiURL + `"}`}}},
		{Content: final},
	}}
	pages := &fakePages{page: specsource.Page{URL: msiURL, Title: "7600", Text: "AM5 65W Radeon Graphics"}}
	part, ok, err := NewVerifier(chat, pages).Verify(context.Background(), cpuCandidateWithoutIGPU(), always)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if part.Specs.IntegratedGraphics == nil || !*part.Specs.IntegratedGraphics {
		t.Fatalf("part = %+v", part)
	}
}

// RAM, slot and drive counts are kept when the page gives them and never stop
// a part from being learned.
func TestDecideOptionalCounts(t *testing.T) {
	if p, ok := Decide(boardCandidate(), boardReport(), fetchedMSI); !ok || p.Specs.MemorySlots != 0 {
		t.Fatalf("board without counts: ok=%v specs=%+v", ok, p.Specs)
	}
	r := boardReport()
	r.Fields["memorySlots"] = different(`4`)
	r.Fields["m2Slots"] = FieldReport{Status: "not_found"}
	p, ok := Decide(boardCandidate(), r, fetchedMSI)
	if !ok || p.Specs.MemorySlots != 4 || p.Specs.M2Slots != 0 {
		t.Fatalf("board with slots: ok=%v specs=%+v", ok, p.Specs)
	}
	r.Fields["memorySlots"] = different(`"lots"`)
	if p, ok := Decide(boardCandidate(), r, fetchedMSI); !ok || p.Specs.MemorySlots != 0 {
		t.Fatalf("bad optional value: ok=%v specs=%+v", ok, p.Specs)
	}
	if !slices.Contains(VerifyFields(builder.Motherboard), "m2Slots") || slices.Contains(RequiredFields(builder.Motherboard), "m2Slots") {
		t.Fatal("m2Slots should be verified but not required")
	}
}
