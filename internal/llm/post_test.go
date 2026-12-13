package llm

import (
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const okReply = `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`

// The relay leaves large plain bodies unanswered, so they must go compressed.
func TestLargeBodiesAreCompressed(t *testing.T) {
	var encodings []string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encodings = append(encodings, r.Header.Get("Content-Encoding"))
		body := io.Reader(r.Body)
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			body = zr
		}
		raw, _ := io.ReadAll(body)
		bodies = append(bodies, string(raw))
		_, _ = io.WriteString(w, okReply)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, APIKey: "k", Model: "m", Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("مادربرد B760 ", 2000)
	for _, text := range []string{"hi", long} {
		if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: text}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(encodings) != 2 || encodings[0] != "" || encodings[1] != "gzip" {
		t.Fatalf("encodings = %q", encodings)
	}
	if !strings.Contains(bodies[1], long) {
		t.Fatal("the compressed body lost the message")
	}
}

// An endpoint that cannot read gzip still gets an answerable request.
func TestGzipRefusedFallsBackToPlain(t *testing.T) {
	var encodings []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encodings = append(encodings, r.Header.Get("Content-Encoding"))
		if r.Header.Get("Content-Encoding") != "" {
			http.Error(w, "unsupported", http.StatusUnsupportedMediaType)
			return
		}
		_, _ = io.WriteString(w, okReply)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, APIKey: "k", Model: "m", Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: strings.Repeat("x", gzipFrom)}}); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(encodings, ",") != "gzip,," {
		t.Fatalf("encodings = %q, want gzip once, then plain", encodings)
	}
}

// The relay never answers a call sent on a connection that sat idle.
func TestConnectionsAreNotReused(t *testing.T) {
	remotes := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remotes[r.RemoteAddr] = true
		_, _ = io.WriteString(w, okReply)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL, APIKey: "k", Model: "m", Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(remotes) != 3 {
		t.Fatalf("3 calls used %d connections", len(remotes))
	}
}
