package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The relay leaves HTTP/2 calls unanswered, so the client must speak HTTP/1.1
// even to a server that offers HTTP/2.
func TestClientSpeaksHTTP1(t *testing.T) {
	proto := make(chan int, 1)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proto <- r.ProtoMajor
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	c, err := New(Options{BaseURL: srv.URL, APIKey: "k", Model: "m", Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	tr := c.http.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	// A custom TLS config turns Go's automatic HTTP/2 off; the real client,
	// with none, would get it. Ask for it as the default would.
	tr.ForceAttemptHTTP2 = true
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	if got := <-proto; got != 1 {
		t.Fatalf("spoke HTTP/%d", got)
	}
}
