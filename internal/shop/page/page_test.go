package page

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/shop"
)

func TestNextData(t *testing.T) {
	html := []byte(`<html><script id="__NEXT_DATA__" type="application/json">{"a":1}</script><script>x</script>`)
	got, err := NextData(html)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("%q %v", got, err)
	}
	if _, err := NextData([]byte("<html></html>")); err == nil {
		t.Fatal("no data accepted")
	}
}

func TestGetCachesRetriesAndMapsStatus(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/limited":
			if hits.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Write([]byte("ok"))
		case "/gone":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	f, err := New(Options{Name: "t", BaseURL: srv.URL + "/", UserAgent: "x", RetryWait: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if b, err := f.Get(ctx, "/limited"); err != nil || string(b) != "ok" || hits.Load() != 2 {
		t.Fatalf("%q %v hits=%d", b, err, hits.Load())
	}
	if _, err := f.Get(ctx, "/limited"); err != nil || hits.Load() != 2 {
		t.Fatalf("not cached: %v hits=%d", err, hits.Load())
	}
	if _, err := f.Get(ctx, "/gone"); !errors.Is(err, shop.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := f.Get(ctx, "/boom"); !errors.Is(err, shop.ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestNewRejectsBadURLs(t *testing.T) {
	for _, o := range []Options{{BaseURL: "ftp://x"}, {BaseURL: "https://x", ProxyURL: "socks5://p:1"}, {BaseURL: ""}} {
		if _, err := New(o); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}
