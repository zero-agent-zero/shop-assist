package httpapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/interview"
)

// Suggester turns a shopping list into a checked, priced build.
type Suggester interface {
	Suggest(ctx context.Context, needs interview.Needs, locale string, allow func() bool) (interview.Result, error)
}

// A suggest is one AI pick (up to two tries of 22 s) and parallel spec reads (12 s each),
// plus repair reads when time is left.
const (
	suggestTimeout = 60 * time.Second
	suggestWrite   = 65 * time.Second
)

type interviewAPI struct {
	*accounts
	suggest Suggester
	general *limiter
	builds  *limiter
	daily   *aiquota.Daily
}

// RegisterInterview serves POST /api/interview/suggest, which builds a PC from
// the visitor's guided answers. A nil suggester means the interview is off:
// it answers 503 ai_disabled. daily is the server-wide AI budget shared with
// other features.
func RegisterInterview(mux *http.ServeMux, suggester Suggester, origin string, daily *aiquota.Daily) {
	a := &interviewAPI{
		accounts: &accounts{origin: origin, clientIP: directClient},
		suggest:  suggester,
		general:  newLimiter(60, time.Minute),
		builds:   newLimiter(3, time.Hour),
		daily:    daily,
	}
	mux.HandleFunc("POST /api/interview/suggest", a.mutation(a.suggestBuild))
}

func validLocale(locale string) bool { return locale == "fa" || locale == "en" }

func limited(w http.ResponseWriter, code, retryAfter string) {
	w.Header().Set("Retry-After", retryAfter)
	apiError(w, http.StatusTooManyRequests, code)
}

func (a *interviewAPI) suggestBuild(w http.ResponseWriter, r *http.Request) {
	if a.suggest == nil {
		apiError(w, http.StatusServiceUnavailable, "ai_disabled")
		return
	}
	ip := a.clientIP(r)
	if !a.general.allow(ip) {
		limited(w, "rate_limited", "60")
		return
	}
	if !a.builds.allow(ip) {
		limited(w, "rate_limited", "3600")
		return
	}
	var input struct {
		Answers interview.Answers `json:"answers"`
		Locale  string            `json:"locale"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !validLocale(input.Locale) {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	needs, err := interview.NeedsFrom(input.Answers)
	switch {
	case err == nil:
	case errors.Is(err, interview.ErrBudgetNeeded):
		apiError(w, http.StatusUnprocessableEntity, "budget_needed")
		return
	default:
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	// The server's default write deadline is shorter than a suggestion.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(suggestWrite))
	ctx, cancel := context.WithTimeout(r.Context(), suggestTimeout)
	defer cancel()
	result, err := a.suggest.Suggest(ctx, needs, input.Locale, a.daily.Allow)
	switch {
	case err == nil:
	case errors.Is(err, interview.ErrRateLimited):
		limited(w, "ai_busy", "3600")
		return
	case errors.Is(err, interview.ErrBrandUnavailable):
		apiError(w, http.StatusUnprocessableEntity, "brand_unavailable")
		return
	case errors.Is(err, interview.ErrAISlow):
		log.Printf("interview suggest: %v", err)
		apiError(w, http.StatusServiceUnavailable, "ai_slow")
		return
	default:
		log.Printf("interview suggest: %v", err)
		apiError(w, http.StatusBadGateway, "unavailable")
		return
	}
	sendJSON(w, http.StatusOK, result)
}
