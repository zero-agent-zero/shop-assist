package httpapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/builder"
	"shop-assist/internal/interview"
)

type fakeSuggester struct {
	calls  int
	needs  interview.Needs
	result interview.Result
	err    error
	denied bool // asks allow() once and reports the answer
}

func (f *fakeSuggester) Suggest(_ context.Context, needs interview.Needs, _ string, allow func() bool) (interview.Result, error) {
	f.calls++
	f.needs = needs
	if f.denied && !allow() {
		return interview.Result{}, interview.ErrRateLimited
	}
	return f.result, f.err
}

const suggestPath = "/api/interview/suggest"

func interviewFixture(dailyLimit int) (*http.ServeMux, *fakeSuggester) {
	suggester := &fakeSuggester{}
	mux := http.NewServeMux()
	RegisterInterview(mux, suggester, testOrigin, aiquota.NewDaily(dailyLimit, time.Now))
	return mux, suggester
}

const suggestBody = `{"answers":{"use":"gaming","detail":"1440p","budgetTomans":60000000,"tier":"balanced","priorities":[],"note":""},"locale":"fa"}`

func TestSuggestEndpointErrors(t *testing.T) {
	mux, suggester := interviewFixture(500)
	suggester.err = interview.ErrUnavailable
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 502, "unavailable")
	suggester.err = errors.New("other")
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 502, "unavailable")
	huge := strings.Replace(suggestBody, "60000000", "1000000000000000", 1)
	expectError(t, priceCall(mux, "POST", suggestPath, huge, "10.0.0.1:1"), 422, "budget_needed")
	if suggester.calls != 2 {
		t.Fatalf("suggester calls: %d", suggester.calls)
	}
	// The three charges above used the hour's allowance of 3.
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 429, "rate_limited")
}

func TestSuggestEndpointBodyChecks(t *testing.T) {
	mux, suggester := interviewFixture(500)
	noBudget := strings.Replace(suggestBody, "60000000", "0", 1)
	expectError(t, priceCall(mux, "POST", suggestPath, noBudget, "10.0.0.1:1"), 422, "budget_needed")
	expectError(t, priceCall(mux, "POST", suggestPath, strings.Replace(suggestBody, `"fa"`, `"xx"`, 1), "10.0.0.2:1"), 400, "invalid_request")
	if suggester.calls != 0 {
		t.Fatal("invalid bodies reached the suggester")
	}
}

func TestSuggestDailyDenial(t *testing.T) {
	mux, suggester := interviewFixture(0)
	suggester.denied = true
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, ""), 429, "ai_busy")
}

func TestSuggestEndpointReturnsResult(t *testing.T) {
	mux, suggester := interviewFixture(500)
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
	mux, suggester := interviewFixture(500)
	suggester.err = fmt.Errorf("%w: cpu", interview.ErrBrandUnavailable)
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 422, "brand_unavailable")
}

func TestSuggestEndpointAISlow(t *testing.T) {
	mux, suggester := interviewFixture(500)
	suggester.err = fmt.Errorf("%w: pick", interview.ErrAISlow)
	expectError(t, priceCall(mux, "POST", suggestPath, suggestBody, "10.0.0.1:1"), 503, "ai_slow")
}

func TestSuggestEndpointAnswers(t *testing.T) {
	mux, suggester := interviewFixture(500)
	body := `{"answers":{"use":"office","budgetTomans":40000000,"note":"needs Excel"},"locale":"en"}`
	if w := priceCall(mux, "POST", suggestPath, body, ""); w.Code != 200 {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	n := suggester.needs
	if n.NeedsGraphics || n.BudgetTomans != 40_000_000 || n.Note != "needs Excel" || len(n.Parts) != 7 {
		t.Fatalf("needs %+v", n)
	}
}

func TestSuggestEndpointBadAnswers(t *testing.T) {
	mux, suggester := interviewFixture(500)
	for i, body := range []string{
		`{"answers":{"use":"mining","budgetTomans":40000000},"locale":"en"}`,
		`{"answers":{"use":"office","detail":"4k","budgetTomans":40000000},"locale":"en"}`,
	} {
		expectError(t, priceCall(mux, "POST", suggestPath, body, fmt.Sprintf("10.0.1.%d:1", i)), 400, "invalid_request")
	}
	if suggester.calls != 0 {
		t.Fatal("bad answers reached the suggester")
	}
}

func TestChatEndpointGone(t *testing.T) {
	mux, _ := interviewFixture(500)
	if w := priceCall(mux, "POST", "/api/interview/chat", `{"turns":[]}`, ""); w.Code != http.StatusNotFound {
		t.Fatalf("chat: %d", w.Code)
	}
}

// A suggest has room for two 22 s pick tries plus the parallel spec reads, and the
// response can still be written after the limit.
func TestSuggestLimitsFitASlowPick(t *testing.T) {
	if suggestTimeout < 60*time.Second || suggestWrite <= suggestTimeout {
		t.Fatalf("suggestTimeout %v, suggestWrite %v", suggestTimeout, suggestWrite)
	}
}
