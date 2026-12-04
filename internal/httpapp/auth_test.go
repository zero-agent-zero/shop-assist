package httpapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"shop-assist/internal/auth"
	"shop-assist/internal/testdb"
)

type captureSender struct{ phone, code string }

func (s *captureSender) SendOTP(_ context.Context, phone, code string) error {
	s.phone, s.code = phone, code
	return nil
}

func TestProductionOTPResponsesDoNotExposeCode(t *testing.T) {
	sender := &captureSender{}
	service, err := auth.New(testdb.Open(t), strings.Repeat("x", 32), sender, false)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterAuth(mux, service, "https://shop.example", true)
	request := func(path, origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	response := request("/api/auth/request-otp", "https://unrelated.example", `{"phone":"09121234567"}`)
	if response.Code != 403 || sender.code != "" {
		t.Fatalf("cross-origin response: %d", response.Code)
	}
	response = request("/api/auth/request-otp", "https://shop.example", `{"phone":"09121234567"}`)
	if response.Code != 200 || sender.phone != "+989121234567" || len(sender.code) != 6 || strings.Contains(response.Body.String(), sender.code) || strings.Contains(response.Body.String(), sender.phone) {
		t.Fatalf("production response: %d %q", response.Code, response.Body.String())
	}
	response = request("/api/auth/verify-otp", "https://shop.example", `{"phone":"09121234567","code":"`+sender.code+`"}`)
	cookies := response.Result().Cookies()
	if response.Code != 200 || len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("verification status %d and cookie count %d", response.Code, len(cookies))
	}
}
