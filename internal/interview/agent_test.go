package interview

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

type agentChatFunc func(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error)

func (f agentChatFunc) Converse(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error) {
	return f(ctx, messages, tools)
}

func setupAgent(t *testing.T, parts []fixturePart, prefs func(*Needs)) (*run, *rig) {
	t.Helper()
	f := newRig(parts)
	needs := needsFor(t, 100_000_000, true)
	if prefs != nil {
		prefs(&needs)
	}
	s := f.suggester()
	cands, err := s.candidates(context.Background(), needs)
	if err != nil {
		t.Fatal(err)
	}
	r := &run{s: s, needs: needs, cands: cands, calls: &aiBudget{allow: f.allow}, reads: map[readKey]specRead{}, now: s.o.Now(), locale: "en"}
	for _, list := range cands {
		for _, c := range list {
			r.remember(c, specRead{result: f.reader.results[refID(c.product.Ref)], known: true})
		}
	}
	return r, f
}

func TestAgentOneTurnFinal(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	calls := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error) {
		calls++
		if !strings.HasPrefix(messages[0].Content, "Step: build\n") || len(tools) != 3 {
			t.Fatalf("first turn: %s (%v)", messages[0].Content, tools)
		}
		return llm.Reply{Content: pickReply(goodPicks, nil)}, nil
	})
	a, err := r.agent(context.Background(), chat)
	if err != nil || len(a.failures) != 0 || calls != 1 {
		t.Fatalf("attempt=%+v calls=%d err=%v", a, calls, err)
	}
}

func TestAgentChecksAndSearchesWithinUserPreferences(t *testing.T) {
	// The cheaper CPU does not match the selected board. A second search
	// offers a matching CPU as well as an Intel product the user excluded.
	r, f := setupAgent(t, brandedParts(), func(n *Needs) { n.CPUBrand = "amd" })
	mismatch := cloneWhy(goodPicks)
	mismatch[builder.CPU] = dk("cpu-5600")
	match := fp("cpu-next", builder.CPU, builder.Specs{Socket: "AM5", PowerWatts: 85, IntegratedGraphics: yes()}, 9_000_000)
	match.part.Manufacturer = "AMD"
	match.part.Model = "Ryzen 5 9600"
	f.add(match)
	newID := dkID(match.part.ID)
	f.prices.searches[defaultQueries[builder.CPU]+" Ryzen upgrade"] = []shop.Listing{f.prices.products[dkID("cpu-14400")], f.prices.products[newID]}
	// Simulate completed parsing for the new CPU, so the subsequent check
	// tests the Go socket rules rather than the fake lookup transport.
	r.remember(candidate{product: f.prices.products[newID], category: builder.CPU},
		specRead{result: f.reader.results[newID], known: true})

	turns := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Reply, error) {
		turns++
		last := messages[len(messages)-1]
		switch turns {
		case 1:
			picks := map[builder.Category]string{}
			for slot, id := range mismatch {
				picks[slot] = id
			}
			raw, _ := json.Marshal(map[string]any{"picks": picks})
			return llm.Reply{ToolCalls: []llm.ToolCall{{ID: "check", Name: "check_build", Arguments: string(raw)}}}, nil
		case 2:
			if last.Role != "tool" || last.ToolCallID != "check" || !strings.Contains(last.Content, "CPU socket AM4, motherboard socket AM5") {
				t.Fatalf("check response: %+v", last)
			}
			return llm.Reply{ToolCalls: []llm.ToolCall{{ID: "search", Name: "search_parts", Arguments: `{"slot":"cpu","query":"Ryzen upgrade"}`}}}, nil
		case 3:
			if last.Role != "tool" || last.ToolCallID != "search" || !strings.Contains(last.Content, dk(match.part.ID)) || strings.Contains(last.Content, dk("cpu-14400")) {
				t.Fatalf("search response: %+v", last)
			}
			updated := cloneWhy(goodPicks)
			updated[builder.CPU] = dk(match.part.ID)
			return llm.Reply{Content: pickReply(updated, nil)}, nil
		default:
			t.Fatal("unexpected turn")
			return llm.Reply{}, nil
		}
	})
	a, err := r.agent(context.Background(), chat)
	if err != nil || len(a.failures) != 0 || a.picks[builder.CPU].product.Ref != dkRef(newID) || turns != 3 {
		t.Fatalf("attempt=%+v turns=%d err=%v", a, turns, err)
	}
}

func TestAgentUsesCheckedFallback(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	calls := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Reply, error) {
		calls++
		if calls == 1 {
			picks := map[builder.Category]string{}
			for slot, id := range goodPicks {
				picks[slot] = id
			}
			raw, _ := json.Marshal(map[string]any{"picks": picks})
			return llm.Reply{ToolCalls: []llm.ToolCall{{ID: "check", Name: "check_build", Arguments: string(raw)}}}, nil
		}
		return llm.Reply{}, errors.New("relay unavailable")
	})
	a, err := r.agent(context.Background(), chat)
	if err != nil || len(a.failures) != 0 || a.picks[builder.CPU].id != goodPicks[builder.CPU] {
		t.Fatalf("attempt=%+v err=%v", a, err)
	}
}

func TestAgentWithholdsToolsNearDeadline(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	calls := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error) {
		calls++
		last := messages[len(messages)-1]
		if len(tools) != 0 || !strings.Contains(last.Content, "final") {
			t.Fatalf("near deadline: %+v tools=%v", last, tools)
		}
		return llm.Reply{Content: pickReply(goodPicks, nil)}, nil
	})
	a, err := r.agent(ctx, chat)
	if err != nil || len(a.failures) != 0 || calls != 1 {
		t.Fatalf("attempt=%+v calls=%d err=%v", a, calls, err)
	}
}

func TestAgentToolLimits(t *testing.T) {
	b := agentBudget{}
	for i := range 13 {
		refusal := b.take("search_parts")
		switch {
		case i < 6 && refusal != "":
			t.Fatalf("call %d refused: %s", i+1, refusal)
		case i == 6 && !strings.Contains(refusal, "search limit"):
			t.Fatalf("seventh search: %s", refusal)
		case i == 12 && !strings.Contains(refusal, "tool limit"):
			t.Fatalf("thirteenth tool call: %s", refusal)
		}
	}
}

// The calls of one turn run at once and each keeps its own answer.
func TestAgentRunsOneTurnsToolsTogether(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	turns := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Reply, error) {
		turns++
		if turns == 1 {
			return llm.Reply{ToolCalls: []llm.ToolCall{
				{ID: "a", Name: "search_parts", Arguments: `{"slot":"cpu","query":"more"}`},
				{ID: "b", Name: "search_parts", Arguments: `{"slot":"cpu","query":"more"}`},
				{ID: "c", Name: "search_parts", Arguments: `{"slot":"memory","query":"more"}`},
				{ID: "d", Name: "get_specs", Arguments: `{"ids":["p:1234567890"]}`},
			}}, nil
		}
		var ids []string
		for _, m := range messages {
			if m.Role == "tool" {
				ids = append(ids, m.ToolCallID)
				if m.ToolCallID == "d" && !strings.Contains(m.Content, "unknown candidate") {
					t.Errorf("answer d = %s", m.Content)
				}
			}
		}
		if strings.Join(ids, "") != "abcd" {
			t.Errorf("tool answers in order %q", ids)
		}
		return llm.Reply{Content: pickReply(goodPicks, nil)}, nil
	})
	if _, err := r.agent(context.Background(), chat); err != nil {
		t.Fatal(err)
	}
}

func TestAgentGetSpecsRejectsUnknownIDs(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	reply, _ := r.agentTool(context.Background(), llm.ToolCall{Name: "get_specs", Arguments: `{"ids":["p:1234567890"]}`})
	if !strings.Contains(reply, "unknown candidate") {
		t.Fatal(reply)
	}
}

func TestAgentGetSpecsReturnsFieldSources(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	id := dkID("cpu-7600")
	c := candidate{category: builder.CPU, product: shop.Listing{Ref: dkRef(id)}}
	r.remember(c, specRead{known: true, result: specread.Result{
		Specs:        builder.Specs{Socket: "AM5", PowerWatts: 85, IntegratedGraphics: yes()},
		FieldSources: map[string]string{"socket": "web"}, SourceURL: "https://amd.com/example", MatchesCategory: true,
	}})
	reply, _ := r.agentTool(context.Background(), llm.ToolCall{Name: "get_specs", Arguments: `{"ids":["` + goodPicks[builder.CPU] + `"]}`})
	if !strings.Contains(reply, `"socket":"AM5"`) || !strings.Contains(reply, `"socket":"web"`) || !strings.Contains(reply, "https://amd.com/example") {
		t.Fatal(reply)
	}
}

func TestAgentGivesOneRoundOfFinalCheckFeedback(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	turns := 0
	chat := agentChatFunc(func(_ context.Context, messages []llm.Message, _ []llm.Tool) (llm.Reply, error) {
		turns++
		switch turns {
		case 1:
			return llm.Reply{Content: pickReply(with(goodPicks, "cpu", dk("cpu-5600")), nil)}, nil
		case 2:
			last := messages[len(messages)-1]
			if last.Role != "user" || !strings.Contains(last.Content, "CPU socket AM4, motherboard socket AM5") {
				t.Fatalf("final-pick feedback: %+v", last)
			}
			return llm.Reply{Content: pickReply(goodPicks, nil)}, nil
		default:
			t.Fatal("unexpected turn")
			return llm.Reply{}, nil
		}
	})
	a, err := r.agent(context.Background(), chat)
	if err != nil || len(a.failures) != 0 || turns != 2 || a.picks[builder.CPU].id != goodPicks[builder.CPU] {
		t.Fatalf("attempt=%+v turns=%d err=%v", a, turns, err)
	}
}

func TestAgentNeverUsesInventedProductID(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	chat := agentChatFunc(func(_ context.Context, _ []llm.Message, _ []llm.Tool) (llm.Reply, error) {
		return llm.Reply{Content: pickReply(with(goodPicks, "cpu", "p:1234567890"), nil)}, nil
	})
	if a, err := r.agent(context.Background(), chat); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("attempt=%+v err=%v", a, err)
	}
}

func TestAgentToolDeadlineReservesFinalAnswerTime(t *testing.T) {
	deadline := time.Now().Add(60 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	toolCtx, stop := agentToolContext(ctx)
	defer stop()
	got, _ := toolCtx.Deadline()
	if want := deadline.Add(-25 * time.Second); !got.Equal(want) {
		t.Fatalf("tool deadline = %v, want %v", got, want)
	}
}

type agentPreviewReader struct {
	*fakeReader
	result specread.Result
}

func (r agentPreviewReader) Preview(context.Context, shop.Ref, builder.Category, func(context.Context) (shop.ProductSpecs, error)) (specread.Result, error) {
	return r.result, nil
}

func TestAgentChecksPartialSpecsFromSearch(t *testing.T) {
	r, f := setupAgent(t, baseParts(), nil)
	cpu := fp("cpu-partial", builder.CPU, builder.Specs{Socket: "AM4"}, 7_000_000)
	f.add(cpu)
	f.prices.searches[defaultQueries[builder.CPU]+" older"] = []shop.Listing{f.prices.products[dkID(cpu.part.ID)]}
	r.s.o.Reader = agentPreviewReader{f.reader, specread.Result{Specs: cpu.part.Specs, MatchesCategory: true}}

	output, _ := r.agentTool(context.Background(), llm.ToolCall{Name: "search_parts", Arguments: `{"slot":"cpu","query":"older"}`})
	if !strings.Contains(output, `"socket":"AM4"`) {
		t.Fatal(output)
	}
	picks := with(goodPicks, "cpu", dk(cpu.part.ID))
	raw, _ := json.Marshal(map[string]any{"picks": picks})
	output, _ = r.agentTool(context.Background(), llm.ToolCall{Name: "check_build", Arguments: string(raw)})
	if !strings.Contains(output, "CPU socket AM4, motherboard socket AM5") || !strings.Contains(output, "powerWatts") || f.reader.count() != 0 {
		t.Fatalf("check response: %s, AI spec reads %d", output, f.reader.count())
	}
}

func TestSuggestFallsBackToPickWhenAgentGivesNoBuild(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	s := r.suggester()
	turns := 0
	s.o.Agent = agentChatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error) {
		turns++
		return llm.Reply{}, errors.New("relay stalled")
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*pickFallbackTime)
	defer cancel()
	res, err := s.Suggest(ctx, needsFor(t, 60_000_000, true), "en", r.allow)
	if err != nil {
		t.Fatal(err)
	}
	if turns != 1 || len(r.chat.calls["Step: pick"]) != 1 || len(res.Selections) != 8 || !res.Passing {
		t.Fatalf("turns %d picks %d selections %d passing %v %v", turns, len(r.chat.calls["Step: pick"]), len(res.Selections), res.Passing, res.Failures)
	}
}

// With no time left for another AI call, Go's own build answers the visitor,
// within the budget and better than the cheapest parts.
func TestBuildsWithoutTheAIWhenItIsLate(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), func(n *Needs) { n.BudgetTomans = 60_000_000 })
	least, _ := r.cheapestFitting()
	res, err := r.withoutAI(context.Background(), ErrAISlow)
	if err != nil || !res.Passing || res.TotalTomans > 60_000_000 || res.TotalTomans <= least {
		t.Fatalf("total %d (least %d) %v, %v", res.TotalTomans, least, res.Failures, err)
	}
}

// Parts whose sockets were never read are not offered as a build.
func TestSuggestReturnsTheErrorWhenNothingIsKnownToFit(t *testing.T) {
	r := newRig(baseParts())
	r.chat.replies["Step: pick"] = []string{pickReply(goodPicks, nil)}
	s := r.suggester()
	s.o.Agent = agentChatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error) {
		return llm.Reply{}, errors.New("relay stalled")
	})
	ctx, cancel := context.WithTimeout(context.Background(), pickFallbackTime/2)
	defer cancel()
	if _, err := s.Suggest(ctx, needsFor(t, 60_000_000, true), "en", r.allow); err == nil {
		t.Fatal("built from parts not known to fit")
	}
	if n := len(r.chat.calls["Step: pick"]); n != 0 {
		t.Fatalf("pick ran %d times", n)
	}
}

// fakeFill records what the interview hands to the background filler.
type fakeFill struct {
	held, released int
	hunted         map[builder.Category]int
	compare        func(map[builder.Category][]shop.Listing)
}

func (f *fakeFill) Enqueue(builder.Category, []shop.Listing) {}
func (f *fakeFill) Hold() func() {
	f.held++
	return func() { f.released++ }
}
func (f *fakeFill) Compare(_ context.Context, parts map[builder.Category][]shop.Listing) {
	if f.compare != nil {
		f.compare(parts)
	}
}
func (f *fakeFill) Hunt(category builder.Category, listings []shop.Listing) {
	if f.hunted == nil {
		f.hunted = map[builder.Category]int{}
	}
	f.hunted[category] += len(listings)
}

func TestSuggestHandsTheAgentsPicksToTheFiller(t *testing.T) {
	r := newRig(baseParts())
	s := r.suggester()
	fill := &fakeFill{}
	s.o.Fill = fill
	s.o.Agent = agentChatFunc(func(context.Context, []llm.Message, []llm.Tool) (llm.Reply, error) {
		return llm.Reply{Content: pickReply(goodPicks, nil)}, nil
	})
	res, err := s.Suggest(context.Background(), needsFor(t, 60_000_000, true), "en", r.allow)
	if err != nil {
		t.Fatal(err)
	}
	if fill.held != 1 || fill.released != 1 {
		t.Fatalf("held %d released %d", fill.held, fill.released)
	}
	total := 0
	for _, n := range fill.hunted {
		total += n
	}
	if total < len(res.Selections) {
		t.Fatalf("hunted %v for %d selections", fill.hunted, len(res.Selections))
	}
}

func TestAgentKeepsItsReasonWhenItGivesNoBuild(t *testing.T) {
	r, _ := setupAgent(t, baseParts(), nil)
	reply := `{"picks":{},"why":{"memory":"بردها DDR5 هستند.","budget":"ارزان‌ترین ترکیب سازگار ۱۴۳ میلیون است."},"alternatives":{}}`
	if _, err := r.agentFinalAttempt(reply); err == nil {
		t.Fatal("an answer with no picks was accepted")
	}
	if want := "ارزان‌ترین ترکیب سازگار ۱۴۳ میلیون است. بردها DDR5 هستند."; r.problem != want {
		t.Fatalf("problem %q, want %q", r.problem, want)
	}
	// Shown only with a failing build.
	a := &attempt{picks: map[builder.Category]candidate{}, why: map[builder.Category]string{}, failures: []string{"memory_type"}}
	if got := r.result(a).Problem; got != r.problem {
		t.Fatalf("failing result problem %q", got)
	}
	a.failures = nil
	if got := r.result(a).Problem; got != "" {
		t.Fatalf("passing result problem %q", got)
	}
}
