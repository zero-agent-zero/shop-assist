package llm

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
)

// gzipFrom is the body size from which requests are sent compressed. The dev
// relay never answers most requests whose body passes about 15 KB, though it
// answers the same prompt in 5-8 s when the body is gzipped (2026-12-13: 18 of
// 18 answered compressed, 1 of 15 plain, at 17-26 KB; under 14 KB all answered
// either way). An interview's later turns, with tool results, are that large.
const gzipFrom = 8 << 10

// post sends a JSON body. A body of gzipFrom bytes or more goes compressed;
// an endpoint that refuses that gets it again as is, and from then on always.
func (c *Client) post(ctx context.Context, url string, body []byte) (*http.Response, error) {
	if len(body) < gzipFrom || c.plainOnly.Load() {
		return c.send(ctx, url, body, "")
	}
	var packed bytes.Buffer
	w := gzip.NewWriter(&packed)
	if _, err := w.Write(body); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, url, packed.Bytes(), "gzip")
	if err != nil || !refusesGzip(resp.StatusCode) {
		return resp, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
	resp.Body.Close()
	resp, err = c.send(ctx, url, body, "")
	if err == nil && resp.StatusCode == http.StatusOK {
		c.plainOnly.Store(true)
	}
	return resp, err
}

// refusesGzip lists what a server that cannot read a compressed body answers.
func refusesGzip(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnsupportedMediaType || status == http.StatusUnprocessableEntity
}

func (c *Client) send(ctx context.Context, url string, body []byte, encoding string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if encoding != "" {
		req.Header.Set("Content-Encoding", encoding)
	}
	return c.http.Do(req)
}
