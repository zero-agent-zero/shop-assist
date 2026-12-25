package httpapp

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"shop-assist/internal/appliance"
)

// The built app loads only same-origin scripts and fonts. Product images may
// come from the enabled shops' image hosts. Inline styles are
// allowed for the CSS custom properties that drive the case animation.
const contentSecurityPolicyTail = "style-src 'self' 'unsafe-inline'; " +
	"font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// contentSecurityPolicy lets product images load from the enabled shops' hosts.
func contentSecurityPolicy(imageHosts []string) string {
	img := "img-src 'self' data:"
	for _, h := range imageHosts {
		img += " " + h
	}
	return "default-src 'self'; " + img + "; " + contentSecurityPolicyTail
}

func NewRouter(assets fs.FS, api http.Handler, ready func(context.Context) error, imageHosts []string) http.Handler {
	csp := contentSecurityPolicy(imageHosts)
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		header.Set("Content-Security-Policy", csp)
		switch {
		case r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/"):
			w.Header().Set("Cache-Control", "no-store")
			api.ServeHTTP(w, r)
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case r.URL.Path == "/healthz":
			fmt.Fprintln(w, "ok")
		case r.URL.Path == "/readyz":
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := ready(ctx); err != nil {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprintln(w, "ok")
		case isClientRoute(r.URL.Path):
			doc, err := fs.ReadFile(assets, "index.html")
			if err != nil {
				http.Error(w, "frontend unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			if r.Method == http.MethodGet {
				w.Write(doc)
			}
		default:
			if isPageRequest(r) {
				// A mistyped or old address: the app shows its own not-found page.
				if doc, err := fs.ReadFile(assets, "index.html"); err == nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Header().Set("Cache-Control", "no-cache")
					w.WriteHeader(http.StatusNotFound)
					if r.Method == http.MethodGet {
						w.Write(doc)
					}
					return
				}
			}
			info, err := fs.Stat(assets, strings.TrimPrefix(r.URL.Path, "/"))
			if err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			files.ServeHTTP(w, r)
		}
	})
}

// isClientRoute lists the paths the single-page app renders. Anything else is
// treated as a static asset so missing files return 404 instead of HTML.
func isClientRoute(path string) bool {
	switch path {
	case "/", "/pc", "/builder", "/profile", "/signin", "/appliances/set", "/appliances/set/interview":
		return true
	}
	if kind, ok := strings.CutPrefix(path, "/appliances"); ok {
		_, known := appliance.Find(strings.TrimPrefix(kind, "/"))
		return kind == "" || kind == "/compare" || known && strings.HasPrefix(kind, "/")
	}
	token, ok := strings.CutPrefix(path, "/share/")
	return ok && token != "" && !strings.Contains(token, "/")
}

// isPageRequest reports whether a browser asks for a page, not for a file or
// the API.
func isPageRequest(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html") && path.Ext(r.URL.Path) == "" &&
		!strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/assets/")
}
