package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testKey = "test-only-key"

func newClient(t *testing.T, base string) *Client {
	t.Helper()
	c, err := New(Options{BaseURL: base, APIKey: testKey, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestChatSendsModelMessagesAndKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testKey {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q", got)
		}
		if strings.Contains(r.URL.String(), testKey) {
			t.Error("key in URL")
		}
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), testKey) {
			t.Error("key in body")
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 2 {
			t.Errorf("body keys = %v, want only model and messages", body)
		}
		if string(body["model"]) != `"m"` {
			t.Errorf("model = %s", body["model"])
		}
		var msgs []Message
		if err := json.Unmarshal(body["messages"], &msgs); err != nil {
			t.Fatal(err)
		}
		if len(msgs) != 2 || msgs[0] != (Message{"system", "sys"}) || msgs[1] != (Message{"user", "hi"}) {
			t.Errorf("messages = %+v", msgs)
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hello"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	if c.Model() != "m" {
		t.Errorf("Model() = %q", c.Model())
	}
	got, err := c.Chat(context.Background(), []Message{{"system", "sys"}, {"user", "hi"}})
	if err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
}

var failures = map[string]http.HandlerFunc{
	"500":        func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) },
	"401":        func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) },
	"429":        func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) },
	"bad json":   func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "{nope") },
	"no choices": func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"choices":[]}`) },
	"empty": func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":"  "}}]}`)
	},
	"echoes key": func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		io.WriteString(w, "bad key "+testKey)
	},
	"slow": func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) },
}

func TestChatFailuresAreUnavailable(t *testing.T) {
	for name, h := range failures {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(h)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			_, err := newClient(t, srv.URL).Chat(ctx, []Message{{"user", "x"}})
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("err = %v, want ErrUnavailable", err)
			}
		})
	}
}

func TestErrorsNeverContainKey(t *testing.T) {
	for name, h := range failures {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(h)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			_, err := newClient(t, srv.URL).Chat(ctx, []Message{{"user", "x"}})
			if err == nil || strings.Contains(err.Error(), testKey) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	// Connection failure: the URL error must not leak anything either.
	_, err := newClient(t, "http://127.0.0.1:1").Chat(context.Background(), nil)
	if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), testKey) {
		t.Errorf("dial err = %v", err)
	}
	_, err = New(Options{BaseURL: "https://x/v1", APIKey: testKey, Model: "m", ProxyURL: "ftp://" + testKey + "@x"})
	if err == nil || strings.Contains(err.Error(), testKey) {
		t.Errorf("proxy err = %v", err)
	}
}

func TestNewValidates(t *testing.T) {
	ok := Options{BaseURL: "https://x/v1", APIKey: testKey, Model: "m"}
	if _, err := New(ok); err != nil {
		t.Fatal(err)
	}
	for name, mod := range map[string]func(*Options){
		"empty key":   func(o *Options) { o.APIKey = "" },
		"empty model": func(o *Options) { o.Model = "" },
		"ftp base":    func(o *Options) { o.BaseURL = "ftp://x" },
		"query base":  func(o *Options) { o.BaseURL = "https://x/v1?a=b" },
		"ftp proxy":   func(o *Options) { o.ProxyURL = "ftp://x" },
	} {
		o := ok
		mod(&o)
		if _, err := New(o); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
