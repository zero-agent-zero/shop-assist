package httpapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/auth"
	"shop-assist/internal/homeset"
)

// HomeSets stores the home lists of each account.
type HomeSets interface {
	HomeSets(ctx context.Context, owner int64) ([]homeset.Set, error)
	SaveHomeSet(ctx context.Context, owner int64, set homeset.Set) (int64, error)
	DeleteHomeSet(ctx context.Context, owner int64, id string) error
}

const (
	homeSetTimeout = 75 * time.Second
	// maxSetBody holds a full set: every kind with long links, and own items.
	maxSetBody = 128 << 10
)

type homeSets struct {
	*accounts
	store   HomeSets
	suggest *homeset.Suggester
	general *limiter
	brands  *limiter
	picks   *limiter
	daily   *aiquota.Daily
}

// RegisterHomeSet serves the account's home lists and the interview that fills
// one. A nil suggester means no shop is enabled. picksPerHour caps suggestions
// per visitor IP; daily is the server-wide AI budget.
func RegisterHomeSet(mux *http.ServeMux, store HomeSets, service *auth.Service, suggester *homeset.Suggester, origin string, secure bool, daily *aiquota.Daily, picksPerHour int) {
	h := &homeSets{accounts: defaultAccounts(service, origin, secure), store: store, suggest: suggester,
		general: newLimiter(120, time.Minute), brands: newLimiter(40, time.Minute), picks: newLimiter(picksPerHour, time.Hour), daily: daily}
	mux.HandleFunc("GET /api/home-sets", h.list)
	mux.HandleFunc("PUT /api/home-sets/{id}", h.mutation(h.save))
	mux.HandleFunc("DELETE /api/home-sets/{id}", h.mutation(h.remove))
	mux.HandleFunc("POST /api/home-set/plan", h.mutation(h.plan))
	mux.HandleFunc("POST /api/home-set/brands", h.mutation(h.listBrands))
	mux.HandleFunc("POST /api/home-set/suggest", h.mutation(h.pick))
}

func (h *homeSets) list(w http.ResponseWriter, r *http.Request) {
	account, err := h.account(r)
	if err != nil {
		authError(w, err)
		return
	}
	sets, err := h.store.HomeSets(r.Context(), account.ID)
	if err != nil {
		apiError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	sendJSON(w, http.StatusOK, map[string][]homeset.Set{"sets": sets})
}

func (h *homeSets) remove(w http.ResponseWriter, r *http.Request) {
	account, err := h.account(r)
	if err != nil {
		authError(w, err)
		return
	}
	id := r.PathValue("id")
	if !homeset.ValidID(id) {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.store.DeleteHomeSet(r.Context(), account.ID, id); err != nil {
		apiError(w, http.StatusInternalServerError, "internal_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *homeSets) save(w http.ResponseWriter, r *http.Request) {
	account, err := h.account(r)
	if err != nil {
		authError(w, err)
		return
	}
	var set homeset.Set
	if !readJSONUpTo(w, r, &set, maxSetBody) {
		return
	}
	set.ID = r.PathValue("id")
	if set.Validate() != nil {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	revision, err := h.store.SaveHomeSet(r.Context(), account.ID, set)
	switch {
	case errors.Is(err, homeset.ErrChanged):
		apiError(w, http.StatusConflict, "set_changed")
	case errors.Is(err, homeset.ErrTooMany):
		apiError(w, http.StatusConflict, "set_limit")
	case err != nil:
		apiError(w, http.StatusInternalServerError, "internal_error")
	default:
		sendJSON(w, http.StatusOK, map[string]int64{"revision": revision})
	}
}

func (h *homeSets) plan(w http.ResponseWriter, r *http.Request) {
	if !h.general.allow(h.clientIP(r)) {
		limited(w, "rate_limited", "60")
		return
	}
	var input struct {
		Answers homeset.Answers `json:"answers"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	plan, err := homeset.NewPlan(input.Answers)
	if err != nil {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	sendJSON(w, http.StatusOK, plan)
}

// listBrands reads live which makers one of the wanted appliances is sold of.
func (h *homeSets) listBrands(w http.ResponseWriter, r *http.Request) {
	if h.suggest == nil {
		apiError(w, http.StatusServiceUnavailable, "shops_disabled")
		return
	}
	var input struct {
		Answers homeset.Answers `json:"answers"`
		Kind    string          `json:"kind"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !h.brands.allow(h.clientIP(r)) {
		limited(w, "rate_limited", "60")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(homeSetTimeout))
	brands, err := h.suggest.Brands(r.Context(), input.Answers, input.Kind)
	switch {
	case err == nil:
		sendJSON(w, http.StatusOK, map[string][]homeset.Brand{"brands": brands})
	case errors.Is(err, homeset.ErrInvalidAnswers):
		apiError(w, http.StatusBadRequest, "invalid_request")
	default:
		log.Printf("home set brands: %v", err)
		apiError(w, http.StatusBadGateway, "shop_unavailable")
	}
}

func (h *homeSets) pick(w http.ResponseWriter, r *http.Request) {
	if h.suggest == nil {
		apiError(w, http.StatusServiceUnavailable, "shops_disabled")
		return
	}
	var input struct {
		Answers homeset.Answers `json:"answers"`
		Locale  string          `json:"locale"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if !validLocale(input.Locale) {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	ip := h.clientIP(r)
	if !h.picks.allow(ip) {
		limited(w, "rate_limited", "3600")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(homeSetTimeout + 5*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), homeSetTimeout)
	defer cancel()
	result, err := h.suggest.Suggest(ctx, input.Answers, input.Locale, h.daily.Allow)
	if err == nil {
		sendJSON(w, http.StatusOK, result)
		return
	}
	// No failure reaches the AI, so none counts against the visitor's hour.
	h.picks.refund(ip)
	var short *homeset.BudgetShortError
	switch {
	case errors.As(err, &short):
		sendJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "budget_short", "minimumTomans": short.MinTomans})
	case errors.Is(err, homeset.ErrBudgetNeeded):
		apiError(w, http.StatusUnprocessableEntity, "budget_needed")
	case errors.Is(err, homeset.ErrInvalidAnswers):
		apiError(w, http.StatusBadRequest, "invalid_request")
	default:
		log.Printf("home set: %v", err)
		apiError(w, http.StatusBadGateway, "shop_unavailable")
	}
}
