package httpapp

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"time"

	"shop-assist/internal/auth"
)

type accounts struct {
	auth     *auth.Service
	origin   string
	secure   bool
	clientIP func(*http.Request) string
}

func RegisterAuth(mux *http.ServeMux, service *auth.Service, origin string, secure bool) {
	(defaultAccounts(service, origin, secure)).register(mux)
}

func defaultAccounts(service *auth.Service, origin string, secure bool) *accounts {
	return &accounts{auth: service, origin: origin, secure: secure, clientIP: directClient}
}

func (a *accounts) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/request-otp", a.mutation(a.requestOTP))
	mux.HandleFunc("POST /api/auth/verify-otp", a.mutation(a.verifyOTP))
	mux.HandleFunc("POST /api/auth/logout", a.mutation(a.logout))
	mux.HandleFunc("GET /api/me", a.me)
}

func (a *accounts) requestOTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Phone string `json:"phone"`
	}
	if !readJSON(w, r, &request) {
		return
	}
	code, err := a.auth.Request(r.Context(), request.Phone, a.clientIP(r))
	if err != nil {
		authError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, struct {
		OK          bool   `json:"ok"`
		StagingCode string `json:"stagingCode,omitempty"`
	}{OK: true, StagingCode: code})
}

func (a *accounts) verifyOTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if !readJSON(w, r, &request) {
		return
	}
	token, err := a.auth.Verify(r.Context(), request.Phone, request.Code, a.clientIP(r))
	if err != nil {
		authError(w, err)
		return
	}
	a.setCookie(w, token, int(auth.SessionTTL/time.Second))
	sendJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *accounts) logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(a.cookieName())
	if err == nil {
		if err := a.auth.Logout(r.Context(), cookie.Value); err != nil {
			authError(w, err)
			return
		}
	}
	a.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (a *accounts) me(w http.ResponseWriter, r *http.Request) {
	account, err := a.account(r)
	if err != nil {
		authError(w, err)
		return
	}
	sendJSON(w, http.StatusOK, account)
}

func (a *accounts) account(r *http.Request) (auth.Account, error) {
	cookie, err := r.Cookie(a.cookieName())
	if err != nil {
		return auth.Account{}, auth.ErrUnauthenticated
	}
	return a.auth.Account(r.Context(), cookie.Value)
}

func (a *accounts) cookieName() string {
	if a.secure {
		return "__Host-shop_session"
	}
	return "shop_session"
}

func (a *accounts) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: a.cookieName(), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode,
	})
}

func (a *accounts) mutation(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Origin"); got != a.origin {
			// %q quotes the client-supplied header so it cannot forge log lines.
			log.Printf("rejected %s %s: origin %q, want %q (open the app at the PUBLIC_ORIGIN address)",
				r.Method, r.URL.Path, got, a.origin)
			apiError(w, http.StatusForbidden, "invalid_origin")
			return
		}
		next(w, r)
	}
}

func directClient(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func readJSON(w http.ResponseWriter, r *http.Request, destination any) bool {
	return readJSONUpTo(w, r, destination, 32<<10)
}

// readJSONUpTo is readJSON for a body that may be up to limit bytes.
func readJSONUpTo(w http.ResponseWriter, r *http.Request, destination any, limit int64) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		apiError(w, http.StatusUnsupportedMediaType, "json_required")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil || decoder.Decode(new(any)) != io.EOF {
		apiError(w, http.StatusBadRequest, "invalid_request")
		return false
	}
	return true
}

func sendJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func apiError(w http.ResponseWriter, status int, code string) {
	sendJSON(w, status, map[string]string{"error": code})
}

func authError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalidPhone):
		apiError(w, http.StatusBadRequest, "invalid_phone")
	case errors.Is(err, auth.ErrInvalidCode):
		apiError(w, http.StatusBadRequest, "invalid_code")
	case errors.Is(err, auth.ErrLimited):
		w.Header().Set("Retry-After", "60")
		apiError(w, http.StatusTooManyRequests, "rate_limited")
	case errors.Is(err, auth.ErrDelivery):
		apiError(w, http.StatusServiceUnavailable, "delivery_unavailable")
	case errors.Is(err, auth.ErrUnauthenticated):
		apiError(w, http.StatusUnauthorized, "sign_in_required")
	default:
		apiError(w, http.StatusInternalServerError, "internal_error")
	}
}
