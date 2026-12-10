package httpapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/builder"
	"shop-assist/internal/interview"
)

type fakeSuggester struct {
	calls  int
	result interview.Result
	err    error
	denied bool // asks allow() once and reports the answer
}

func (f *fakeSuggester) Suggest(_ context.Context, _ interview.Needs, _ string, allow func() bool) (interview.Result, error) {
	f.calls++
	if f.denied && !allow() {
		return interview.Result{}, interview.ErrRateLimited
	}
	return f.result, f.err
}

const (
	chatPath    = "/api/interview/chat"
	suggestPath = "/api/interview/suggest"
)

func interviewFixture(reply string, dailyLimit int) (*http.ServeMux, *fakeChatter, *fakeSuggester) {
	chat := &fakeChatter{reply: reply}
	suggester := &fakeSuggester{}
	mux := http.NewServeMux()
	RegisterInterview(mux, chat, suggester, testOrigin, aiquota.NewDaily(dailyLimit, time.Now))
	return mux, chat, suggester
}

const oneTurn = `{"turns":[{"role":"visitor","text":"a PC for games"}],"locale":"en","suggestNow":false}`

func TestChatEndpoint(t *testing.T) {
	mux, chat, _ := interviewFixture(`{"ask":"Which games?"}`, 500)
	w := priceCall(mux, "POST", chatPath, oneTurn, "10.0.0.1:1")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ask":"Which games?"}` {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	for name, body := range map[string]string{
		"too many turns":    `{"turns":[{"role":"visitor","text":"a"},{"role":"assistant","text":"b"},{"role":"visitor","text":"c"},{"role":"assistant","text":"d"},{"role":"visitor","text":"e"},{"role":"assistant","text":"f"},{"role":"visitor","text":"g"},{"role":"assistant","text":"h"}],"locale":"en"}`,
		"six visitor turns": `{"turns":[{"role":"visitor","text":"a"},{"role":"assistant","text":"b"},{"role":"visitor","text":"c"},{"role":"assistant","text":"d"},{"role":"visitor","text":"e"},{"role":"assistant","text":"f"},{"role":"visitor","text":"g"},{"role":"assistant","text":"h"},{"role":"visitor","text":"i"},{"role":"assistant","text":"j"},{"role":"visitor","text":"k"}],"locale":"en"}`,
		"wrong order":       `{"turns":[{"role":"assistant","text":"a"}],"locale":"en"}`,
		"too long":          `{"turns":[{"role":"visitor","text":"` + strings.Repeat("x", 601) + `"}],"locale":"en"}`,
	} {
		w := priceCall(mux, "POST", chatPath, body, "10.0.0.1:1")
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	expectError(t, priceCall(mux, "POST", chatPath, strings.Replace(oneTurn, `"en"`, `"de"`, 1), "10.0.0.1:1"), 400, "invalid_request")
	if chat.calls != 1 {
		t.Fatalf("invalid bodies reached the AI: %d calls", chat.calls)
	}

	req := httptest.NewRequest("POST", chatPath, strings.NewReader(oneTurn))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	expectError(t, w, 403, "invalid_origin")

	off := http.NewServeMux()
	RegisterInterview(off, nil, nil, testOrigin, aiquota.NewDaily(500, time.Now))
	expectError(t, priceCall(off, "POST", chatPath, oneTurn, ""), 503, "ai_disabled")
	expectError(t, priceCall(off, "POST", suggestPath, `{}`, ""), 503, "ai_disabled")
}

func TestChatReturnsNeeds(t *testing.T) {
	reply := `{"ready":true,"needs":{"budgetTomans":60000000,"summary":"games","needsGraphics":false,"parts":{}}}`
	mux, _, _ := interviewFixture(reply, 500)
	w := priceCall(mux, "POST", chatPath, oneTurn, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"needs":{"budgetTomans":60000000`) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

func TestChatBudgetNeeded(t *testing.T) {
	reply := `{"needs":{"budgetTomans":0,"summary":"x","needsGraphics":true,"parts":{}}}`
	mux, _, _ := interviewFixture(reply, 500)
	body := strings.Replace(oneTurn, `"suggestNow":false`, `"suggestNow":true`, 1)
	expectError(t, priceCall(mux, "POST", chatPath, body, ""), 422, "budget_needed")
}

func TestChatOutOfRangeBudgetAsksAgain(t *testing.T) {
	reply := `{"needs":{"budgetTomans":500,"summary":"x","needsGraphics":true,"parts":{}}}`
	mux, _, _ := interviewFixture(reply, 500)
	body := strings.Replace(oneTurn, `"suggestNow":false`, `"suggestNow":true`, 1)
	expectError(t, priceCall(mux, "POST", chatPath, body, ""), 422, "budget_needed")
}

func TestChatUnusableReply(t *testing.T) {
	mux, chat, _ := interviewFixture(`{"foo":1}`, 500)
	expectError(t, priceCall(mux, "POST", chatPath, oneTurn, ""), 502, "unavailable")
	chat.reply, chat.err = "", errors.New("boom")
	expectError(t, priceCall(mux, "POST", chatPath, oneTurn, ""), 502, "unavailable")
}

func TestChatRateLimits(t *testing.T) {
	mux, chat, _ := interviewFixture(`{"ask":"Which games?"}`, 500)
	for i := 1; i <= 20; i++ {
		if w := priceCall(mux, "POST", chatPath, oneTurn, "10.0.0.1:1"); w.Code != 200 {
			t.Fatalf("turn %d: %d %s", i, w.Code, w.Body)
		}
	}
	w := priceCall(mux, "POST", chatPath, oneTurn, "10.0.0.1:1")
	expectError(t, w, 429, "rate_limited")
	if chat.calls != 20 {
		t.Fatalf("chat calls: %d", chat.calls)
	}
	if w := priceCall(mux, "POST", chatPath, oneTurn, "10.0.0.2:1"); w.Code != 200 {
		t.Fatalf("other IP: %d", w.Code)
	}

	busy, chat, _ := interviewFixture(`{"ask":"Which games?"}`, 1)
	if w := priceCall(busy, "POST", chatPath, oneTurn, "10.0.0.1:1"); w.Code != 200 {
		t.Fatalf("first: %d", w.Code)
	}
	expectError(t, priceCall(busy, "POST", chatPath, oneTurn, "10.0.0.1:1"), 429, "ai_busy")
	if chat.calls != 1 {
		t.Fatalf("chat calls after daily limit: %d", chat.calls)
	}
}

func TestChatDailyDenialRefundsHourlyCharge(t *testing.T) {
	mux, _, _ := interviewFixture(`{"ask":"Which games?"}`, 0)
	for i := 0; i < 25; i++ {
		expectError(t, priceCall(mux, "POST", chatPath, oneTurn, "10.0.0.1:1"), 429, "ai_busy")
	}
}

const suggestBody = `{"needs":{"budgetTomans":60000000,"summary":"games","needsGraphics":true,"parts":{}},"locale":"fa"}`

func TestSuggestEndpointErrors(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 500)
	suggester.err = interview.ErrUnavailable
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 502, "unavailable")
	suggester.err = errors.New("other")
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 502, "unavailable")
	huge := strings.Replace(suggestBody, "60000000", "1000000000000000", 1)
	expectError(t, priceCall(mux, "POST", suggestPath, huge, "10.0.0.1:1"), 400, "invalid_request")
	if suggester.calls != 2 {
		t.Fatalf("suggester calls: %d", suggester.calls)
	}
	// The three charges above used the hour's allowance of 3.
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 429, "rate_limited")
}

func TestSuggestEndpointBodyChecks(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 500)
	noBudget := strings.Replace(suggestBody, "60000000", "0", 1)
	expectError(t, priceCall(mux, "POST", suggestPath, noBudget, "10.0.0.1:1"), 422, "budget_needed")
	expectError(t, priceCall(mux, "POST", suggestPath, strings.Replace(suggestBody, `"fa"`, `"xx"`, 1), "10.0.0.2:1"), 400, "invalid_request")
	if suggester.calls != 0 {
		t.Fatal("invalid bodies reached the suggester")
	}
}

func TestSuggestDailyDenial(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 0)
	suggester.denied = true
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, ""), 429, "ai_busy")
}

func TestSuggestEndpointReturnsResult(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 500)
	suggester.result = interview.Result{TotalTomans: 5, BudgetTomans: 60000000, Passing: true}
	suggester.result.Selections = []builder.Selection{{CatalogID: "dk-7", DigikalaToken: "signed.token"}}
	w := priceCall(mux, "POST", suggestPath, suggestBody, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"totalTomans":5`) || !strings.Contains(w.Body.String(), `"passing":true`) ||
		!strings.Contains(w.Body.String(), `"digikalaToken":"signed.token"`) {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}

func TestFeaturesReportInterview(t *testing.T) {
	mux := http.NewServeMux()
	RegisterFeatures(mux, Features{Digikala: true, AISpecs: true, Interview: true})
	w := priceCall(mux, "GET", "/api/features", "", "")
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"digikala":true,"aiSpecs":true,"interview":true}` {
		t.Fatalf("features: %d %s", w.Code, w.Body)
	}
}

func TestSuggestEndpointBrandUnavailable(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 500)
	suggester.err = fmt.Errorf("%w: cpu", interview.ErrBrandUnavailable)
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 422, "brand_unavailable")
}

func TestSuggestEndpointAISlow(t *testing.T) {
	mux, _, suggester := interviewFixture(``, 500)
	suggester.err = fmt.Errorf("%w: pick", interview.ErrAISlow)
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 503, "ai_slow")
}
