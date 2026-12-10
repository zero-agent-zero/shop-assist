package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type responseTransport func(*http.Request) (*http.Response, error)

func (f responseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestRespondSendsSearchFiltersAndReadsFunctionCall(t *testing.T) {
	client := newClient(t, "https://relay.example/nested/v1/")
	client.http.Transport = responseTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.Path != "/nested/v1/responses" {
			t.Errorf("request = %s %s", req.Method, req.URL)
		}
		if req.Header.Get("Authorization") != "Bearer "+testKey || req.Header.Get("Content-Type") != "application/json" {
			t.Error("authorization or content type missing")
		}
		var payload struct {
			Model string `json:"model"`
			Input string `json:"input"`
			Store *bool  `json:"store"`
			Tools []struct {
				Type    string `json:"type"`
				Name    string `json:"name"`
				Strict  bool   `json:"strict"`
				Filters struct {
					Domains []string `json:"allowed_domains"`
				} `json:"filters"`
				Parameters json.RawMessage `json:"parameters"`
			} `json:"tools"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		if payload.Model != "m" || payload.Input != "read the board specs" || payload.Store == nil || *payload.Store || len(payload.Tools) != 2 {
			t.Errorf("unexpected payload %+v", payload)
		} else {
			search, save := payload.Tools[0], payload.Tools[1]
			if search.Type != "web_search" || !slices.Equal(search.Filters.Domains, []string{"msi.com"}) ||
				save.Type != "function" || save.Name != "save_specs" || !save.Strict || len(save.Parameters) == 0 {
				t.Errorf("unexpected tools %+v", payload.Tools)
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{
			"status":"completed",
			"output":[
				{"type":"web_search_call","status":"completed"},
				{"type":"message","content":[{"type":"output_text","text":"I found a product."}]},
				{"type":"function_call","id":"fc_123","call_id":"call_123","name":"save_specs","arguments":"{\"socket\":\"LGA1700\"}"}
			]
		}`))}, nil
	})
	reply, err := client.Respond(context.Background(), "read the board specs", []ResponseTool{
		{Type: "web_search", AllowedDomains: []string{"msi.com"}},
		{Type: "function", Name: "save_specs", Parameters: json.RawMessage(`{"type":"object"}`)},
	})
	if err != nil || len(reply.ToolCalls) != 1 || reply.Content != "I found a product." {
		t.Fatalf("reply = %+v, %v", reply, err)
	}
	if want := (ToolCall{ID: "call_123", Name: "save_specs", Arguments: `{"socket":"LGA1700"}`}); reply.ToolCalls[0] != want {
		t.Errorf("tool call = %+v, want %+v", reply.ToolCalls[0], want)
	}
}

func TestRespondUsesFallbackAndKeepsSecretsOutOfLogs(t *testing.T) {
	const key = "testlowercasekey"
	var logs []string
	client, err := New(Options{
		BaseURL: "https://relay.example/v1", APIKey: key, Model: "primary", FallbackModels: []string{"fallback"},
		Logf: func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	client.http.Transport = responseTransport(func(req *http.Request) (*http.Response, error) {
		var payload struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
		}
		calls = append(calls, payload.Model)
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"` + key + `","message":"raw web text"}}`)),
		}, nil
	})
	_, err = client.Respond(context.Background(), "find motherboard", nil)
	if !errors.Is(err, ErrUnavailable) || !slices.Equal(calls, []string{"primary", "fallback"}) {
		t.Fatalf("calls = %v, error = %v", calls, err)
	}
	if all := strings.Join(logs, "\n") + err.Error(); strings.Contains(all, key) || strings.Contains(all, "raw web text") {
		t.Fatal("provider body or key appeared in output")
	}
}
