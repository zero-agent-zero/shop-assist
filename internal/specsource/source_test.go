package specsource

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func TestFetchPageRefuses(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	s, err := New(Options{Hosts: DefaultHosts})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{
		"http://169.254.169.254/",
		"https://msi.com.evil.example/x",
		"https://evilmsi.com/x",
		"ftp://msi.com/x",
		"https://user@msi.com/x",
		"https://msi.com:8443/x",
		"http://msi.com/x",
		"msi.com/x",
	} {
		if _, err := s.FetchPage(context.Background(), u); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("%s: err = %v, want ErrNotAllowed", u, err)
		}
	}
	// Host matching is case-insensitive on the parsed hostname.
	if !s.manufacturerOK(mustParse(t, "https://WWW.MSI.com/x")) {
		t.Error("uppercase host should be allowed")
	}
	if hits.Load() != 0 {
		t.Errorf("requests made: %d", hits.Load())
	}

	// A redirect to a host off the list is refused.
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/secret", http.StatusFound)
	}))
	defer redir.Close()
	// Different "host": localhost vs 127.0.0.1.
	rurl := strings.Replace(redir.URL, "127.0.0.1", "localhost", 1)
	s, _ = New(Options{Hosts: []string{"localhost"}, AllowHTTP: true})
	if _, err := s.FetchPage(context.Background(), rurl); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("redirect: err = %v, want ErrNotAllowed", err)
	}
	if hits.Load() != 0 {
		t.Errorf("redirect target was requested")
	}
}

func TestFetchPageTooManyRedirects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer srv.Close()
	s, _ := New(Options{Hosts: []string{"127.0.0.1"}, AllowHTTP: true})
	if _, err := s.FetchPage(context.Background(), srv.URL); !errors.Is(err, ErrNotAllowed) {
		t.Errorf("err = %v, want ErrNotAllowed", err)
	}
}

func TestFetchPageText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html><head><title>B650 TOMAHAWK</title><style>p{}</style></head><body><script>x()</script><p>Socket&nbsp;AM5</p></body></html>`))
	}))
	defer srv.Close()
	s, _ := New(Options{Hosts: []string{"127.0.0.1"}, AllowHTTP: true})
	p, err := s.FetchPage(context.Background(), srv.URL+"/p")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "B650 TOMAHAWK" || !strings.Contains(p.Text, "Socket AM5") || strings.Contains(p.Text, "x()") || strings.Contains(p.Text, "p{}") {
		t.Errorf("page = %+v", p)
	}
}

func TestFetchPageTruncates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<p>" + strings.Repeat("é ", 3<<20/3) + "</p>"))
	}))
	defer srv.Close()
	s, _ := New(Options{Hosts: []string{"127.0.0.1"}, AllowHTTP: true})
	p, err := s.FetchPage(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if n := utf8.RuneCountInString(p.Text); n == 0 || n > 20000 {
		t.Errorf("runes = %d", n)
	}
}

func TestWikipediaSearchAndRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		switch {
		case q.Get("list") == "search":
			if q.Get("srsearch") != "ryzen 5 7600" || q.Get("srlimit") != "5" {
				t.Errorf("query = %v", q)
			}
			w.Write([]byte(`{"query":{"search":[{"title":"Ryzen 5 7600"},{"title":"Zen 4"}]}}`))
		case q.Get("action") == "parse":
			w.Write([]byte(`{"parse":{"title":"Ryzen 5 7600","text":"<div><table class=\"infobox\"><tr><th>Socket</th><td>AM5</td></tr></table></div>"}}`))
		}
	}))
	defer srv.Close()
	s, err := New(Options{WikipediaBaseURL: srv.URL, AllowHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	titles, err := s.SearchWikipedia(context.Background(), "ryzen 5 7600")
	if err != nil || len(titles) != 2 || titles[0] != "Ryzen 5 7600" {
		t.Fatalf("titles = %v, %v", titles, err)
	}
	p, err := s.ReadWikipedia(context.Background(), titles[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(p.URL, "/wiki/Ryzen_5_7600") || !strings.Contains(p.Text, "AM5") {
		t.Errorf("page = %+v", p)
	}
	// http Wikipedia is refused without AllowHTTP.
	if _, err := New(Options{WikipediaBaseURL: srv.URL}); err == nil {
		t.Error("http base accepted without AllowHTTP")
	}
}

func TestServerErrorIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	s, _ := New(Options{Hosts: []string{"127.0.0.1"}, WikipediaBaseURL: srv.URL, AllowHTTP: true})
	if _, err := s.FetchPage(context.Background(), srv.URL); !errors.Is(err, ErrUnavailable) {
		t.Errorf("fetch err = %v", err)
	}
	if _, err := s.ReadWikipedia(context.Background(), "X"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("wiki err = %v", err)
	}
}

func mustParse(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestBodyCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("a", 3<<20)))
	}))
	defer srv.Close()
	s, _ := New(Options{AllowHTTP: true})
	body, _, err := s.get(context.Background(), mustParse(t, srv.URL), func(*url.URL) bool { return true }, "*/*", "text/plain")
	if err != nil || len(body) != maxBody {
		t.Errorf("len = %d, err = %v", len(body), err)
	}
}

func TestHTMLToTextStripping(t *testing.T) {
	_, text := htmlToText(`<p>a</p><script>x</style>y</script><p>b</p><style>q</style>c<noscript>n</noscript><p>d</p><script>never closed <p>e`)
	if text != "a b c d" {
		t.Errorf("text = %q", text)
	}
}

func TestWikipediaErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error":{"code":"x","info":"nope"}}`))
	}))
	defer srv.Close()
	s, _ := New(Options{WikipediaBaseURL: srv.URL, AllowHTTP: true})
	if _, err := s.SearchWikipedia(context.Background(), "q"); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}

func TestContentTypeRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		w.Write([]byte("%PDF"))
	}))
	defer srv.Close()
	s, _ := New(Options{Hosts: []string{"127.0.0.1"}, AllowHTTP: true})
	if _, err := s.FetchPage(context.Background(), srv.URL); !errors.Is(err, ErrUnavailable) {
		t.Errorf("err = %v", err)
	}
}
