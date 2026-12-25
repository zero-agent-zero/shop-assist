package httpapp

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"shop-assist/internal/appliance"
	"shop-assist/internal/shop"
)

// maxCompared bounds a comparison: more columns than this cannot be read.
const maxCompared = 4

// applianceBudget bounds a whole search or comparison.
const applianceBudget = 20 * time.Second

type appliances struct {
	*accounts
	service *appliance.Service
	limit   *limiter
}

// RegisterAppliances serves the home appliances search and comparison.
// service == nil means no shop is enabled: the endpoints answer 503.
func RegisterAppliances(mux *http.ServeMux, service *appliance.Service, origin string) {
	a := &appliances{accounts: &accounts{origin: origin, clientIP: directClient}, service: service, limit: newLimiter(40, time.Minute)}
	mux.HandleFunc("GET /api/appliances/search", a.search)
	mux.HandleFunc("GET /api/appliances/compare", a.compare)
}

// ready reads the kind and reports whether the request may go on, answering
// it otherwise.
func (a *appliances) ready(w http.ResponseWriter, r *http.Request) (appliance.Kind, bool) {
	if a.service == nil {
		apiError(w, http.StatusServiceUnavailable, "shops_disabled")
		return appliance.Kind{}, false
	}
	kind, ok := appliance.Find(r.URL.Query().Get("kind"))
	if !ok {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return kind, false
	}
	if !a.limit.allow(a.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return kind, false
	}
	// Reading several pages of both shops can pass the server's default.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(applianceBudget + 10*time.Second))
	return kind, true
}

func (a *appliances) search(w http.ResponseWriter, r *http.Request) {
	kind, ok := a.ready(w, r)
	if !ok {
		return
	}
	values := r.URL.Query()
	var choice appliance.Choice
	if code := values.Get("choice"); code != "" {
		if choice, ok = kind.Choice(code); !ok {
			apiError(w, http.StatusBadRequest, "invalid_request")
			return
		}
	}
	words := normalizeQuery(values.Get("q"))
	page := 1
	if value := values.Get("page"); value != "" {
		page, _ = strconv.Atoi(value)
	}
	if utf8.RuneCountInString(words) > maxQueryRunes || page < 1 || page > maxSearchPage {
		apiError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), applianceBudget)
	defer cancel()
	result, ok := a.service.Search(ctx, kind, choice, words, page)
	if !ok {
		apiError(w, http.StatusBadGateway, "shop_unavailable")
		return
	}
	result.HasMore = result.HasMore && page < maxSearchPage
	sendJSON(w, http.StatusOK, result)
}

func (a *appliances) compare(w http.ResponseWriter, r *http.Request) {
	kind, ok := a.ready(w, r)
	if !ok {
		return
	}
	var refs []shop.Ref
	for _, value := range r.URL.Query()["ref"] {
		ref, err := shop.ParseRef(value)
		if err != nil {
			apiError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 || len(refs) > maxCompared {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), applianceBudget)
	defer cancel()
	items, failed, err := a.service.Compare(ctx, kind, refs)
	if err != nil {
		apiError(w, http.StatusBadGateway, "shop_unavailable")
		return
	}
	sendJSON(w, http.StatusOK, struct {
		Items  []appliance.Compared `json:"items"`
		Failed []shop.Ref           `json:"failed"`
	}{items, failed})
}
