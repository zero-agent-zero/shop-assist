package httpapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRouterSeparatesApplicationRoutesFromMissingResources(t *testing.T) {
	assets := fstest.MapFS{
		"index.html":    {Data: []byte("<html>Shop Assist</html>")},
		"assets/app.js": {Data: []byte("console.log('Shop Assist')")},
	}
	handler := NewRouter(assets, http.NewServeMux(), func(context.Context) error { return errors.New("db down") }, nil)
	for _, tc := range []struct {
		path     string
		accept   string
		status   int
		contains string
	}{
		{"/pc", "text/html", 200, "Shop Assist"},
		{"/builder", "text/html", 200, "Shop Assist"},
		{"/share/abc", "text/html", 200, "Shop Assist"},
		{"/appliances", "text/html", 200, "Shop Assist"},
		{"/appliances/washer", "text/html", 200, "Shop Assist"},
		{"/appliances/compare", "text/html", 200, "Shop Assist"},
		{"/appliances/set", "text/html", 200, "Shop Assist"},
		{"/appliances/set/interview", "text/html", 200, "Shop Assist"},
		{"/appliances/set/other", "text/html", 404, "Shop Assist"},
		{"/appliances/spaceship", "text/html", 404, "Shop Assist"},
		{"/no-such-page", "text/html", 404, "Shop Assist"},
		{"/no-such-page", "*/*", 404, "404 page not found"},
		{"/share/abc/extra", "text/html", 404, "Shop Assist"},
		{"/api/no-such-route", "text/html", 404, "404 page not found"},
		{"/assets/missing.js", "text/html", 404, ""},
		{"/missing.png", "text/html", 404, "404 page not found"},
		{"/readyz", "", 503, "not ready"},
		{"/healthz", "", 200, "ok"},
		{"/assets/app.js", "*/*", 200, "console.log"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, tc.path, nil)
			request.Header.Set("Accept", tc.accept)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.contains) {
				t.Fatalf("got %d %q", response.Code, response.Body.String())
			}
		})
	}
}

func TestRouterAllowsShopImageHosts(t *testing.T) {
	handler := NewRouter(fstest.MapFS{"index.html": {Data: []byte("x")}}, http.NewServeMux(), func(context.Context) error { return nil }, []string{"https://dkstatics-public.digikala.com"})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	csp := response.Header().Get("Content-Security-Policy")
	for _, directive := range strings.Split(csp, ";") {
		if fields := strings.Fields(directive); len(fields) > 0 && fields[0] == "img-src" {
			if !strings.Contains(directive, " https://dkstatics-public.digikala.com") {
				t.Fatalf("img-src %q", directive)
			}
			return
		}
	}
	t.Fatalf("no img-src in %q", csp)
}
