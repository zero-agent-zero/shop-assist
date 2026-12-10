package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
		if len(msgs) != 2 || msgs[0].Role != "system" || msgs[0].Content != "sys" || msgs[1].Role != "user" || msgs[1].Content != "hi" {
			t.Errorf("messages = %+v", msgs)
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hello"}}]}`)
	}))
	defer srv.Close()
	c := newClient(t, srv.URL+"/v1/")
	if c.Model() != "m" {
		t.Errorf("Model() = %q", c.Model())
	}
	got, err := c.Chat(context.Background(), []Message{{Role: "system", Content: "sys"}, {Role: "user", Content: "hi"}})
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
	"code echoes key": func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"message":"bad key `+testKey+`","code":"`+testKey+`"}}`)
	},
}

// The provider's error code (e.g. insufficient_quota) tells a spent balance
// apart from a rate limit; the message, which may echo input, stays out.
func TestStatusErrorNamesProviderCode(t *testing.T) {
	cases := map[string]struct{ body, want, absent string }{
		"string code": {`{"error":{"message":"balance 0.08 left","type":"insufficient_quota","code":"insufficient_quota"}}`, "status 429 (insufficient_quota)", "balance"},
		"type only":   {`{"error":{"message":"slow down","type":"rate_limit_exceeded","code":null}}`, "status 429 (rate_limit_exceeded)", "slow down"},
		"no json":     {`Too Many Requests`, "status 429", "("},
		"odd code":    {`{"error":{"code":"has spaces and <b>"}}`, "status 429", "("},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(429)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			_, err := newClient(t, srv.URL).Chat(context.Background(), []Message{{Role: "user", Content: "x"}})
			if !errors.Is(err, ErrUnavailable) || !strings.HasSuffix(err.Error(), tc.want) || strings.Contains(err.Error(), tc.absent) {
				t.Fatalf("err = %v, want suffix %q without %q", err, tc.want, tc.absent)
			}
		})
	}
}

func TestChatFailuresAreUnavailable(t *testing.T) {
	for name, h := range failures {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(h)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			_, err := newClient(t, srv.URL).Chat(ctx, []Message{{Role: "user", Content: "x"}})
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
			_, err := newClient(t, srv.URL).Chat(ctx, []Message{{Role: "user", Content: "x"}})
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

func decodeBody(t *testing.T, r *http.Request) map[string]json.RawMessage {
	t.Helper()
	var body map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

var fetchTool = Tool{
	Name:        "fetch_spec_page",
	Description: "Fetch a manufacturer page",
	Parameters:  json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`),
}

func TestConverseSendsToolsAndParsesToolCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		var tools []struct {
			Type     string `json:"type"`
			Function struct {
				Name       string          `json:"name"`
				Parameters json.RawMessage `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(body["tools"], &tools); err != nil {
			t.Fatal(err)
		}
		if len(tools) != 1 || tools[0].Type != "function" || tools[0].Function.Name != "fetch_spec_page" ||
			!strings.Contains(string(tools[0].Function.Parameters), `"url"`) {
			t.Errorf("tools = %s", body["tools"])
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"fetch_spec_page","arguments":"{\"url\":\"https://msi.com/x\"}"}}]}}]}`)
	}))
	defer srv.Close()
	rep, err := newClient(t, srv.URL).Converse(context.Background(), []Message{{Role: "user", Content: "go"}}, []Tool{fetchTool})
	if err != nil {
		t.Fatal(err)
	}
	want := ToolCall{ID: "call_1", Name: "fetch_spec_page", Arguments: `{"url":"https://msi.com/x"}`}
	if len(rep.ToolCalls) != 1 || rep.ToolCalls[0] != want || rep.Content != "" {
		t.Errorf("reply = %+v", rep)
	}
}

func TestConverseSendsToolResults(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := decodeBody(t, r)
		var msgs []map[string]json.RawMessage
		if err := json.Unmarshal(body["messages"], &msgs); err != nil {
			t.Fatal(err)
		}
		if len(msgs) != 3 {
			t.Fatalf("messages = %s", body["messages"])
		}
		if string(msgs[1]["content"]) != "null" {
			t.Errorf("assistant content = %s", msgs[1]["content"])
		}
		if !strings.Contains(string(msgs[1]["tool_calls"]), `"id":"call_1"`) ||
			!strings.Contains(string(msgs[1]["tool_calls"]), `"type":"function"`) ||
			!strings.Contains(string(msgs[1]["tool_calls"]), `"name":"fetch_spec_page"`) {
			t.Errorf("tool_calls = %s", msgs[1]["tool_calls"])
		}
		if string(msgs[2]["tool_call_id"]) != `"call_1"` || string(msgs[2]["content"]) != `"page"` {
			t.Errorf("tool message = %v", msgs[2])
		}
		if _, ok := msgs[0]["tool_calls"]; ok {
			t.Error("user message has tool_calls")
		}
		if _, ok := msgs[0]["tool_call_id"]; ok {
			t.Error("user message has tool_call_id")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"done"}}]}`)
	}))
	defer srv.Close()
	rep, err := newClient(t, srv.URL).Converse(context.Background(), []Message{
		{Role: "user", Content: "go"},
		{Role: "assistant", ToolCalls: []ToolCall{{ID: "call_1", Name: "fetch_spec_page", Arguments: `{"url":"u"}`}}},
		{Role: "tool", ToolCallID: "call_1", Content: "page"},
	}, []Tool{fetchTool})
	if err != nil || rep.Content != "done" {
		t.Fatalf("got %+v, %v", rep, err)
	}
}

func TestConverseEmptyReplyIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":null}}]}`)
	}))
	defer srv.Close()
	_, err := newClient(t, srv.URL).Converse(context.Background(), []Message{{Role: "user", Content: "x"}}, nil)
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestChatOmitsTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := decodeBody(t, r)["tools"]; ok {
			t.Error("tools key sent by Chat")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	if got, err := newClient(t, srv.URL).Chat(context.Background(), []Message{{Role: "user", Content: "x"}}); err != nil || got != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestLiveTools(t *testing.T) {
	if os.Getenv("OPENAI_LIVE") != "1" {
		t.Skip("set OPENAI_LIVE=1 to call the real relay")
	}
	c, err := New(Options{
		BaseURL: os.Getenv("OPENAI_BASE_URL"), APIKey: os.Getenv("OPENAI_API_KEY"),
		Model: os.Getenv("OPENAI_MODEL"), Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatal("live client configuration is invalid")
	}
	ping := Tool{
		Name: "ping", Description: "Echo a word back",
		Parameters: json.RawMessage(`{"type":"object","properties":{"word":{"type":"string"}},"required":["word"]}`),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rep, err := c.Converse(ctx, []Message{
		{Role: "system", Content: "You must call the ping tool with word \"hello\"."},
		{Role: "user", Content: "Ping now."},
	}, []Tool{ping})
	if err != nil {
		t.Fatal("live call failed")
	}
	if len(rep.ToolCalls) != 1 || rep.ToolCalls[0].Name != "ping" {
		t.Fatalf("expected one ping tool call, got %d calls", len(rep.ToolCalls))
	}
}

func TestFallbackModelsTriedInOrderAfterFailure(t *testing.T) {
	var tried []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		tried = append(tried, body.Model)
		if body.Model != "third" {
			http.Error(w, "locked", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL + "/v1", APIKey: testKey, Model: "first", FallbackModels: []string{"second", "third"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}})
	if err != nil || got != "ok" {
		t.Fatalf("Chat = %q, %v", got, err)
	}
	if strings.Join(tried, ",") != "first,second,third" {
		t.Errorf("tried %v", tried)
	}
}

func TestFallbackNotUsedOnSuccessOrWhenAllFail(t *testing.T) {
	var tried []string
	fail := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		tried = append(tried, body.Model)
		if fail {
			http.Error(w, "locked", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	c, err := New(Options{BaseURL: srv.URL + "/v1", APIKey: testKey, Model: "first", FallbackModels: []string{"second"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("all failing: err = %v", err)
	}
	if strings.Join(tried, ",") != "first,second" {
		t.Errorf("all failing tried %v", tried)
	}
	tried, fail = nil, false
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(tried, ",") != "first" {
		t.Errorf("success tried %v", tried)
	}
}

func TestCallsAreLoggedWithKeyRedacted(t *testing.T) {
	fail := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"bad key ` + testKey + `"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	defer srv.Close()
	var lines []string
	c, err := New(Options{BaseURL: srv.URL + "/v1", APIKey: testKey, Model: "m",
		Logf: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "ping"}}); err == nil {
		t.Fatal("want error")
	}
	fail = false
	if _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "ping"}}); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(lines, "\n")
	if strings.Contains(all, testKey) {
		t.Errorf("key leaked into log:\n%s", all)
	}
	for _, want := range []string{"failed", "status=429", "rate_limited", "[REDACTED]", `"content":"ping"`, "ok in", `"content":"pong"`} {
		if !strings.Contains(all, want) {
			t.Errorf("log missing %q:\n%s", want, all)
		}
	}
}
