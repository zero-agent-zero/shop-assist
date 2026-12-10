package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ResponseTool describes a built-in or function tool in a Responses request.
type ResponseTool struct {
	Type           string
	Name           string
	Description    string
	Parameters     json.RawMessage
	AllowedDomains []string
}

type webSearchFilters struct {
	AllowedDomains []string `json:"allowed_domains"`
}

type wireResponseTool struct {
	Type        string            `json:"type"`
	Name        string            `json:"name,omitempty"`
	Description string            `json:"description,omitempty"`
	Parameters  json.RawMessage   `json:"parameters,omitempty"`
	Strict      bool              `json:"strict,omitempty"`
	Filters     *webSearchFilters `json:"filters,omitempty"`
}

type responseReasoning struct {
	Effort string `json:"effort"`
}

type responsesRequest struct {
	Model     string             `json:"model"`
	Input     string             `json:"input"`
	Tools     []wireResponseTool `json:"tools,omitempty"`
	Store     bool               `json:"store"`
	Reasoning *responseReasoning `json:"reasoning,omitempty"`
}

type responsesReply struct {
	Status string `json:"status"`
	Output []struct {
		Type      string `json:"type"`
		Status    string `json:"status"`
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Content   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
}

// Respond posts a Responses request through the configured relay. It returns
// function calls for the caller to handle and uses the same fallback models
// and concurrency limit as Converse.
func (c *Client) Respond(ctx context.Context, input string, tools []ResponseTool) (Reply, error) {
	req := responsesRequest{Model: c.model, Input: input}
	if effort := ReasoningEffort(ctx); effort != "" {
		req.Reasoning = &responseReasoning{Effort: effort}
	}
	for _, tool := range tools {
		wire := wireResponseTool{Type: tool.Type, Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters}
		switch tool.Type {
		case "function":
			wire.Strict = true
		case "web_search":
			if len(tool.AllowedDomains) > 0 {
				wire.Filters = &webSearchFilters{AllowedDomains: tool.AllowedDomains}
			}
		}
		req.Tools = append(req.Tools, wire)
	}
	rep, err := c.respond(ctx, req)
	for _, model := range c.fallback {
		if err == nil || ctx.Err() != nil {
			break
		}
		req.Model = model
		rep, err = c.respond(ctx, req)
	}
	return rep, err
}

func (c *Client) respond(ctx context.Context, req responsesRequest) (_ Reply, err error) {
	release, err := acquire(ctx)
	if err != nil {
		return Reply{}, err
	}
	defer release()
	start := time.Now()
	defer func() {
		// Avoid logging web results or function arguments.
		elapsed := time.Since(start).Round(time.Millisecond)
		model := c.logBody([]byte(req.Model))
		if err != nil {
			c.logf("llm: responses model=%s failed after %s err=%s", model, elapsed, c.logBody([]byte(err.Error())))
			return
		}
		c.logf("llm: responses model=%s ok in %s", model, elapsed)
	}()

	data, err := json.Marshal(req)
	if err != nil {
		return Reply{}, fmt.Errorf("%w: encode responses request", ErrUnavailable)
	}
	endpoint := strings.TrimSuffix(c.endpoint, "/chat/completions") + "/responses"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return Reply{}, fmt.Errorf("%w: build responses request", ErrUnavailable)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.key)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return Reply{}, fmt.Errorf("%w: %w", ErrUnavailable, ctx.Err())
		}
		return Reply{}, fmt.Errorf("%w: responses request failed", ErrUnavailable)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		if code := providerCode(resp.Body); code != "" && !strings.Contains(code, c.key) {
			return Reply{}, fmt.Errorf("%w: responses status %d (%s)", ErrUnavailable, resp.StatusCode, code)
		}
		return Reply{}, fmt.Errorf("%w: responses status %d", ErrUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return Reply{}, fmt.Errorf("%w: read responses body", ErrUnavailable)
	}

	var out responsesReply
	if err := json.Unmarshal(body, &out); err != nil {
		return Reply{}, fmt.Errorf("%w: invalid responses body", ErrUnavailable)
	}
	if out.Status != "" && out.Status != "completed" {
		return Reply{}, fmt.Errorf("%w: responses request did not complete", ErrUnavailable)
	}
	var reply Reply
	var messages []string
	for _, item := range out.Output {
		if item.Status != "" && item.Status != "completed" {
			continue
		}
		switch item.Type {
		case "function_call":
			reply.ToolCalls = append(reply.ToolCalls, ToolCall{
				ID: item.CallID, Name: item.Name, Arguments: item.Arguments,
			})
		case "message":
			for _, content := range item.Content {
				if content.Type == "output_text" && content.Text != "" {
					messages = append(messages, content.Text)
				}
			}
		}
	}
	reply.Content = strings.Join(messages, "\n")
	if strings.TrimSpace(reply.Content) == "" && len(reply.ToolCalls) == 0 {
		return Reply{}, fmt.Errorf("%w: empty responses reply", ErrUnavailable)
	}
	return reply, nil
}
