// Package llm is a small stdlib client for OpenAI-compatible chat completion
// endpoints. It is used by the spec reader and is meant to be reused by the
// needs interview project.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	maxBody   = 1 << 20
	userAgent = "shop-assist/1.0"
)

// ErrUnavailable is wrapped by every Chat failure. Errors never carry the
// response body or the API key.
var ErrUnavailable = errors.New("language model unavailable")

// Message is one chat message.
type Message struct {
	Role       string     `json:"role"` // "system" | "user" | "assistant" | "tool"
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"-"` // assistant messages only
	ToolCallID string     `json:"-"` // tool messages only
}

// ToolCall is a function call requested by the model. Arguments is the raw
// JSON string the model produced.
type ToolCall struct{ ID, Name, Arguments string }

// Tool describes a function the model may call.
type Tool struct {
	Name, Description string
	Parameters        json.RawMessage // JSON Schema object
}

// Reply is the model's answer: text, tool calls, or both.
type Reply struct {
	Content   string
	ToolCalls []ToolCall
}

// Options configures a Client.
type Options struct {
	BaseURL  string        // e.g. https://dev.xaviro.ir/v1 (path kept, trailing slash trimmed)
	APIKey   string        // required
	Model    string        // required
	ProxyURL string        // optional http(s) proxy
	Timeout  time.Duration // default 15s; callers bound each call with ctx
}

// Client posts chat completions.
type Client struct {
	endpoint string
	key      string
	model    string
	http     *http.Client
}

// New builds a Client.
func New(o Options) (*Client, error) {
	if o.APIKey == "" {
		return nil, errors.New("llm: API key required")
	}
	if o.Model == "" {
		return nil, errors.New("llm: model required")
	}
	base, err := url.Parse(strings.TrimRight(o.BaseURL, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" ||
		base.RawQuery != "" || base.ForceQuery || base.Fragment != "" || base.User != nil {
		return nil, errors.New("llm: invalid base URL")
	}
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	tr := &http.Transport{}
	if o.ProxyURL != "" {
		pu, err := url.Parse(o.ProxyURL)
		if err != nil || pu.Host == "" {
			return nil, errors.New("llm: invalid proxy URL")
		}
		switch pu.Scheme {
		case "http", "https":
		default:
			return nil, errors.New("llm: unsupported proxy scheme")
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &Client{
		endpoint: base.String() + "/chat/completions",
		key:      o.APIKey,
		model:    o.Model,
		http: &http.Client{
			Transport: tr,
			Timeout:   o.Timeout,
			// Never forward the key to a redirect target.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Model returns the configured model name.
func (c *Client) Model() string { return c.model }

type wireFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
	Arguments   *string         `json:"arguments,omitempty"`
}

type wireToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    *string        `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireTool struct {
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []wireMessage `json:"messages"`
	Tools    []wireTool    `json:"tools,omitempty"`
	// ReasoningEffort is set from WithReasoningEffort.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content   *string        `json:"content"`
			ToolCalls []wireToolCall `json:"tool_calls"`
		} `json:"message"`
	} `json:"choices"`
}

// Chat posts the messages without tools and returns choices[0].message.content.
func (c *Client) Chat(ctx context.Context, messages []Message) (string, error) {
	rep, err := c.Converse(ctx, messages, nil)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(rep.Content) == "" {
		return "", fmt.Errorf("%w: empty response", ErrUnavailable)
	}
	return rep.Content, nil
}

// Converse posts the messages, offering the tools when there are any, and
// returns the model's text and tool calls. A reply with neither is an error.
func (c *Client) Converse(ctx context.Context, messages []Message, tools []Tool) (Reply, error) {
	release, err := acquire(ctx)
	if err != nil {
		return Reply{}, err
	}
	defer release()
	req := chatRequest{Model: c.model, Messages: make([]wireMessage, 0, len(messages)),
		ReasoningEffort: ReasoningEffort(ctx)}
	for _, m := range messages {
		wm := wireMessage{Role: m.Role, ToolCallID: m.ToolCallID}
		if m.Content != "" || len(m.ToolCalls) == 0 {
			content := m.Content
			wm.Content = &content
		}
		for _, tc := range m.ToolCalls {
			args := tc.Arguments
			wm.ToolCalls = append(wm.ToolCalls, wireToolCall{
				ID: tc.ID, Type: "function", Function: wireFunction{Name: tc.Name, Arguments: &args},
			})
		}
		req.Messages = append(req.Messages, wm)
	}
	for _, t := range tools {
		req.Tools = append(req.Tools, wireTool{Type: "function", Function: wireFunction{
			Name: t.Name, Description: t.Description, Parameters: t.Parameters,
		}})
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Reply{}, fmt.Errorf("%w: encode request", ErrUnavailable)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return Reply{}, fmt.Errorf("%w: build request", ErrUnavailable)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		// The transport error embeds the URL; report only the cause class.
		if ctx.Err() != nil {
			return Reply{}, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
		}
		return Reply{}, fmt.Errorf("%w: request failed", ErrUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Reply{}, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	var out chatResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&out); err != nil {
		return Reply{}, fmt.Errorf("%w: invalid response", ErrUnavailable)
	}
	if len(out.Choices) == 0 {
		return Reply{}, fmt.Errorf("%w: empty response", ErrUnavailable)
	}
	var rep Reply
	{
		m := out.Choices[0].Message
		if m.Content != nil {
			rep.Content = *m.Content
		}
		for _, tc := range m.ToolCalls {
			args := ""
			if tc.Function.Arguments != nil {
				args = *tc.Function.Arguments
			}
			rep.ToolCalls = append(rep.ToolCalls, ToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: args})
		}
	}
	if strings.TrimSpace(rep.Content) == "" && len(rep.ToolCalls) == 0 {
		return Reply{}, fmt.Errorf("%w: empty response", ErrUnavailable)
	}
	return rep, nil
}
