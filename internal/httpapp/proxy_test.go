package httpapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientAddressOnlyUsesHeaderFromTrustedProxy(t *testing.T) {
	handler := WithTrustedProxies(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, directClient(r))
	}), []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")})
	for _, tc := range []struct{ remote, header, want string }{
		{"203.0.113.8:1234", "198.51.100.1", "203.0.113.8"},
		{"192.0.2.7:1234", "198.51.100.1", "198.51.100.1"},
		{"192.0.2.7:1234", "198.51.100.1, 203.0.113.2", "192.0.2.7"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.remote
		r.Header.Set("X-Real-IP", tc.header)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if got := w.Body.String(); got != tc.want {
			t.Errorf("%s via %s = %s, want %s", tc.header, tc.remote, got, tc.want)
		}
	}
}
