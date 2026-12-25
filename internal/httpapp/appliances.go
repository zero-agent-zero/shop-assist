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
	mux.HandleFunc("GET /api/appliances/prices", a.prices)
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
	return kind, a.admit(w, r)
}

// admit applies the rate limit and gives the reply time to be read live.
func (a *appliances) admit(w http.ResponseWriter, r *http.Request) bool {
	if !a.limit.allow(a.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return false
	}
	// Reading several pages of both shops can pass the server's default.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(applianceBudget + 10*time.Second))
	return true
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
	refs, ok := readRefs(w, r, maxCompared)
	if !ok {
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

// maxPriced bounds a price check; a home set has one listing per kind.
const maxPriced = 24

// prices reads what listings cost now, for a set that was saved earlier.
func (a *appliances) prices(w http.ResponseWriter, r *http.Request) {
	if a.service == nil {
		apiError(w, http.StatusServiceUnavailable, "shops_disabled")
		return
	}
	refs, ok := readRefs(w, r, maxPriced)
	if !ok || !a.admit(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), applianceBudget)
	defer cancel()
	prices, failed := a.service.Prices(ctx, refs)
	sendJSON(w, http.StatusOK, struct {
		Prices []appliance.Price `json:"prices"`
		Failed []shop.Ref        `json:"failed"`
	}{prices, failed})
}

// readRefs reads 1 to limit different ref parameters, answering a bad request.
func readRefs(w http.ResponseWriter, r *http.Request, limit int) ([]shop.Ref, bool) {
	var refs []shop.Ref
	for _, value := range r.URL.Query()["ref"] {
		ref, err := shop.ParseRef(value)
		if err != nil {
			apiError(w, http.StatusBadRequest, "invalid_request")
			return nil, false
		}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 || len(refs) > limit {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return nil, false
	}
	return refs, true
}
