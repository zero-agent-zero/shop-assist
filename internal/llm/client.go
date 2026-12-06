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
	Role    string `json:"role"` // "system" | "user"
	Content string `json:"content"`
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

type chatRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

// Chat posts the messages and returns choices[0].message.content.
func (c *Client) Chat(ctx context.Context, messages []Message) (string, error) {
	body, err := json.Marshal(chatRequest{Model: c.model, Messages: messages})
	if err != nil {
		return "", fmt.Errorf("%w: encode request", ErrUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("%w: build request", ErrUnavailable)
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		// The transport error embeds the URL; report only the cause class.
		if ctx.Err() != nil {
			return "", fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
		}
		return "", fmt.Errorf("%w: request failed", ErrUnavailable)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	var out chatResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&out); err != nil {
		return "", fmt.Errorf("%w: invalid response", ErrUnavailable)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("%w: empty response", ErrUnavailable)
	}
	return out.Choices[0].Message.Content, nil
}
