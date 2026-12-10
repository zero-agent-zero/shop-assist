package httpapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
)

type specs struct {
	*accounts
	source  pricing.SpecSource
	reader  *specread.Reader
	signer  pricing.Signer
	general *limiter
	hourly  *limiter
	daily   *aiquota.Daily
}

// RegisterSpecs serves POST /api/specs/digikala. A nil source or reader means
// AI reading is off: the endpoint answers 503 ai_disabled. daily is the
// server-wide AI budget shared with other features; each IP gets 10 an hour.
func RegisterSpecs(mux *http.ServeMux, source pricing.SpecSource, reader *specread.Reader, signer pricing.Signer, origin string, daily *aiquota.Daily) {
	s := &specs{
		accounts: &accounts{origin: origin, clientIP: directClient},
		source:   source,
		reader:   reader,
		signer:   signer,
		general:  newLimiter(60, time.Minute),
		hourly:   newLimiter(10, time.Hour),
		daily:    daily,
	}
	mux.HandleFunc("POST /api/specs/digikala", s.mutation(s.read))
}

func (s *specs) read(w http.ResponseWriter, r *http.Request) {
	if s.source == nil || s.reader == nil {
		apiError(w, http.StatusServiceUnavailable, "ai_disabled")
		return
	}
	ip := s.clientIP(r)
	if !s.general.allow(ip) {
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	var input struct {
		DigikalaToken string           `json:"digikalaToken"`
		Category      builder.Category `json:"category"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	quote, err := s.signer.Verify(input.DigikalaToken)
	if err != nil {
		apiError(w, http.StatusBadRequest, "invalid_quote")
		return
	}
	if !builder.ValidCategory(input.Category) {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	load := func(ctx context.Context) (pricing.ProductSpecs, error) {
		return s.source.Specs(ctx, quote.ProductID)
	}
	allow := func() bool { return s.allowRead(ip) }
	res, err := s.reader.ReadWithWeb(r.Context(), quote.ProductID, input.Category, load, allow)
	switch {
	case err == nil:
	case errors.Is(err, specread.ErrRateLimited):
		w.Header().Set("Retry-After", "3600")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
		return
	case errors.Is(err, specread.ErrSourceUnavailable):
		apiError(w, http.StatusBadGateway, "digikala_unavailable")
		return
	default:
		apiError(w, http.StatusBadGateway, "ai_unavailable")
		return
	}
	aiFields := res.AIFields
	if aiFields == nil {
		aiFields = []string{}
	}
	sendJSON(w, http.StatusOK, struct {
		Specs           builder.Specs     `json:"specs"`
		AIFields        []string          `json:"aiFields"`
		MatchesCategory bool              `json:"matchesCategory"`
		Cached          bool              `json:"cached"`
		FieldSources    map[string]string `json:"fieldSources,omitempty"`
		SourceURL       string            `json:"sourceUrl,omitempty"`
	}{res.Specs, aiFields, res.MatchesCategory, res.Cached, res.FieldSources, res.SourceURL})
}

// allowRead charges one uncached read to the IP's hourly limit and the
// server's daily limit, or to neither when either denies it.
func (s *specs) allowRead(ip string) bool {
	if !s.hourly.allow(ip) {
		return false
	}
	if !s.daily.Allow() {
		s.hourly.refund(ip)
		return false
	}
	return true
}
