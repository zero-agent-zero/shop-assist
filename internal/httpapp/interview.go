package httpapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/interview"
	"shop-assist/internal/specread"
)

// Suggester turns a shopping list into a checked, priced build.
type Suggester interface {
	Suggest(ctx context.Context, needs interview.Needs, locale string, allow func() bool) (interview.Result, error)
}

const (
	chatTimeout    = 15 * time.Second
	suggestTimeout = 45 * time.Second
	suggestWrite   = 50 * time.Second
)

type interviewAPI struct {
	*accounts
	chat    specread.Chatter
	suggest Suggester
	general *limiter
	turns   *limiter
	builds  *limiter
	daily   *aiquota.Daily
}

// RegisterInterview serves POST /api/interview/chat and /api/interview/suggest.
// A nil chat or suggester means the interview is off: both answer 503
// ai_disabled. daily is the server-wide AI budget shared with other features.
func RegisterInterview(mux *http.ServeMux, chat specread.Chatter, suggester Suggester, origin string, daily *aiquota.Daily) {
	a := &interviewAPI{
		accounts: &accounts{origin: origin, clientIP: directClient},
		chat:     chat,
		suggest:  suggester,
		general:  newLimiter(60, time.Minute),
		turns:    newLimiter(20, time.Hour),
		builds:   newLimiter(3, time.Hour),
		daily:    daily,
	}
	mux.HandleFunc("POST /api/interview/chat", a.mutation(a.chatTurn))
	mux.HandleFunc("POST /api/interview/suggest", a.mutation(a.suggestBuild))
}

func validLocale(locale string) bool { return locale == "fa" || locale == "en" }

func limited(w http.ResponseWriter, code, retryAfter string) {
	w.Header().Set("Retry-After", retryAfter)
	apiError(w, http.StatusTooManyRequests, code)
}

func (a *interviewAPI) chatTurn(w http.ResponseWriter, r *http.Request) {
	if a.chat == nil || a.suggest == nil {
		apiError(w, http.StatusServiceUnavailable, "ai_disabled")
		return
	}
	ip := a.clientIP(r)
	if !a.general.allow(ip) {
		limited(w, "rate_limited", "60")
		return
	}
	var input struct {
		Turns      []interview.Turn `json:"turns"`
		Locale     string           `json:"locale"`
		SuggestNow bool             `json:"suggestNow"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !validLocale(input.Locale) || interview.ValidateTranscript(input.Turns) != nil {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if !a.turns.allow(ip) {
		limited(w, "rate_limited", "3600")
		return
	}
	if !a.daily.Allow() {
		a.turns.refund(ip)
		limited(w, "ai_busy", "3600")
		return
	}
	final := interview.Final(input.Turns, input.SuggestNow)
	ctx, cancel := context.WithTimeout(r.Context(), chatTimeout)
	defer cancel()
	reply, err := a.chat.Chat(ctx, interview.ChatPrompt(input.Turns, input.Locale, final))
	if err != nil {
		log.Printf("interview chat: %v", err)
		apiError(w, http.StatusBadGateway, "unavailable")
		return
	}
	parsed, err := interview.ParseChat(reply, final)
	switch {
	case err == nil:
	case errors.Is(err, interview.ErrBudgetNeeded):
		apiError(w, http.StatusUnprocessableEntity, "budget_needed")
		return
	default:
		log.Printf("interview chat: %v", err)
		apiError(w, http.StatusBadGateway, "unavailable")
		return
	}
	sendJSON(w, http.StatusOK, parsed)
}

func (a *interviewAPI) suggestBuild(w http.ResponseWriter, r *http.Request) {
	if a.chat == nil || a.suggest == nil {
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
		Needs  interview.Needs `json:"needs"`
		Locale string          `json:"locale"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !validLocale(input.Locale) {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	needs, err := input.Needs.Normalize()
	switch {
	case err == nil:
	case errors.Is(err, interview.ErrBudgetNeeded) && input.Needs.BudgetTomans == 0:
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
