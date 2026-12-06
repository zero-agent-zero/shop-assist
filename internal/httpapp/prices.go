package httpapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

const (
	maxQueryRunes = 100
	maxQuoteItems = 10
	// quoteBudget bounds a whole quote request so a slow source cannot hold it
	// past the server's write timeout; items not reached in time are failed.
	quoteBudget = 15 * time.Second
)

type prices struct {
	*accounts
	source pricing.PriceSource
	signer pricing.Signer
	search *limiter
	quote  *limiter
	now    func() time.Time
}

// signedQuote is a quote plus the token that lets a build selection use it.
type signedQuote struct {
	Quote builder.DigikalaQuote `json:"quote"`
	Token string                `json:"token"`
}

// RegisterPrices serves Digikala search and quotes. source == nil means
// Digikala is disabled: the endpoints answer 503 and features reports false.
func RegisterPrices(mux *http.ServeMux, source pricing.PriceSource, signer pricing.Signer, origin string) {
	p := &prices{
		accounts: &accounts{origin: origin, clientIP: directClient},
		source:   source,
		signer:   signer,
		search:   newLimiter(30, time.Minute),
		quote:    newLimiter(20, time.Minute),
		now:      time.Now,
	}
	mux.HandleFunc("GET /api/features", p.features)
	mux.HandleFunc("GET /api/prices/digikala/search", p.searchProducts)
	mux.HandleFunc("POST /api/prices/digikala/quote", p.mutation(p.quoteProducts))
}

func (p *prices) features(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, http.StatusOK, map[string]bool{"digikala": p.source != nil})
}

// ready reports whether a price request may go on, answering it otherwise.
func (p *prices) ready(w http.ResponseWriter, r *http.Request, l *limiter) bool {
	if p.source == nil {
		apiError(w, http.StatusServiceUnavailable, "digikala_disabled")
		return false
	}
	// WithTrustedProxies has already set RemoteAddr to the real client.
	if !l.allow(p.clientIP(r)) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return false
	}
	return true
}

func (p *prices) sign(q builder.DigikalaQuote) signedQuote {
	return signedQuote{Quote: q, Token: p.signer.Sign(q)}
}

func (p *prices) searchProducts(w http.ResponseWriter, r *http.Request) {
	if !p.ready(w, r, p.search) {
		return
	}
	query := normalizeQuery(r.URL.Query().Get("q"))
	if query == "" || utf8.RuneCountInString(query) > maxQueryRunes {
		apiError(w, http.StatusBadRequest, "invalid_query")
		return
	}
	found, err := p.source.Search(r.Context(), query)
	if err != nil {
		apiError(w, http.StatusBadGateway, "digikala_unavailable")
		return
	}
	now := p.now().UTC()
	products := make([]signedQuote, 0, len(found))
	for _, product := range found {
		products = append(products, p.sign(pricing.Refresh(nil, product, now)))
	}
	sendJSON(w, http.StatusOK, map[string][]signedQuote{"products": products})
}

func (p *prices) quoteProducts(w http.ResponseWriter, r *http.Request) {
	if !p.ready(w, r, p.quote) {
		return
	}
	var input struct {
		Items []struct {
			ProductID int64  `json:"productId"`
			Previous  string `json:"previous"`
		} `json:"items"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	if len(input.Items) == 0 || len(input.Items) > maxQuoteItems {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	previous := make([]*builder.DigikalaQuote, len(input.Items))
	for i, item := range input.Items {
		if item.ProductID <= 0 {
			apiError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		if item.Previous == "" {
			continue
		}
		quote, err := p.signer.Verify(item.Previous)
		if err != nil || quote.ProductID != item.ProductID {
			apiError(w, http.StatusBadRequest, "invalid_quote")
			return
		}
		previous[i] = &quote
	}

	ctx, cancel := context.WithTimeout(r.Context(), quoteBudget)
	defer cancel()
	quotes := make([]signedQuote, 0, len(input.Items))
	failed := make([]int64, 0)
	for i, item := range input.Items {
		product, err := p.source.Product(ctx, item.ProductID)
		now := p.now().UTC()
		switch {
		case err == nil:
			quotes = append(quotes, p.sign(pricing.Refresh(previous[i], product, now)))
		case errors.Is(err, pricing.ErrNotFound) && previous[i] != nil:
			quotes = append(quotes, p.sign(pricing.Gone(*previous[i], now)))
		default:
			failed = append(failed, item.ProductID)
		}
	}
	sendJSON(w, http.StatusOK, struct {
		Quotes []signedQuote `json:"quotes"`
		Failed []int64       `json:"failed"`
	}{quotes, failed})
}

// normalizeQuery turns Persian and Arabic digits into Latin ones and
// collapses whitespace, matching latinDigits in web/src/lib/draft.ts.
func normalizeQuery(value string) string {
	return strings.Join(strings.Fields(latinDigits(value)), " ")
}

func latinDigits(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, value)
}
