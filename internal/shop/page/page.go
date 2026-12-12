// Package page holds what shops that serve web pages (not JSON APIs) share: a
// fetcher with a base URL, optional proxy, short cache, in-flight limit and
// one Retry-After retry, and the extraction of a page's embedded data.
package page

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/shop"
)

const (
	maxBody       = 6 << 20 // product pages are about 1 MB
	maxCacheItems = 40
	maxRetryWait  = 2 * time.Second
)

// Options configures a Fetcher.
type Options struct {
	Name        string // shop code, for error text
	BaseURL     string
	ProxyURL    string // optional
	UserAgent   string
	Timeout     time.Duration // default 8s
	CacheTTL    time.Duration // default 2m
	MaxInFlight int           // default 3
	RetryWait   time.Duration // wait before retrying a 429 without Retry-After; default 700ms
}

type entry struct {
	at   time.Time
	body []byte
}

// Fetcher gets pages from one shop.
type Fetcher struct {
	name, base, ua string
	http           *http.Client
	ttl, retryWait time.Duration
	slots          chan struct{}

	mu    sync.Mutex
	cache map[string]entry
}

// New builds a Fetcher.
func New(o Options) (*Fetcher, error) {
	base, err := url.Parse(strings.TrimRight(o.BaseURL, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, fmt.Errorf("%s: invalid base URL", o.Name)
	}
	if o.Timeout <= 0 {
		o.Timeout = 8 * time.Second
	}
	if o.CacheTTL <= 0 {
		o.CacheTTL = 2 * time.Minute
	}
	if o.MaxInFlight <= 0 {
		o.MaxInFlight = 3
	}
	if o.RetryWait <= 0 {
		o.RetryWait = 700 * time.Millisecond
	}
	tr := &http.Transport{}
	if o.ProxyURL != "" {
		pu, err := url.Parse(o.ProxyURL)
		if err != nil || pu.Host == "" {
			return nil, fmt.Errorf("%s: invalid proxy URL", o.Name)
		}
		if pu.Scheme != "http" && pu.Scheme != "https" {
			return nil, fmt.Errorf("%s: unsupported proxy scheme", o.Name)
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &Fetcher{
		name: o.Name, base: base.String(), ua: o.UserAgent,
		http: &http.Client{Transport: tr, Timeout: o.Timeout},
		ttl:  o.CacheTTL, retryWait: o.RetryWait,
		slots: make(chan struct{}, o.MaxInFlight),
		cache: map[string]entry{},
	}, nil
}

// Base is the base URL without a trailing slash.
func (f *Fetcher) Base() string { return f.base }

// Get returns the body of base+path. A 404 is shop.ErrNotFound; any other
// failure is shop.ErrUnavailable. A 429 is waited out once.
func (f *Fetcher) Get(ctx context.Context, path string) ([]byte, error) {
	if body, ok := f.cached(path); ok {
		return body, nil
	}
	select {
	case f.slots <- struct{}{}:
		defer func() { <-f.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %v", shop.ErrUnavailable, ctx.Err())
	}
	body, wait, err := f.fetch(ctx, path)
	if wait > 0 {
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			body, _, err = f.fetch(ctx, path)
		case <-ctx.Done():
		}
		timer.Stop()
	}
	if err != nil {
		return nil, err
	}
	f.store(path, body)
	return body, nil
}

func (f *Fetcher) fetch(ctx context.Context, path string) ([]byte, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.base+path, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %v", shop.ErrUnavailable, err)
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("User-Agent", f.ua)
	resp, err := f.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s request failed", shop.ErrUnavailable, f.name)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, 0, shop.ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, f.retryAfter(resp.Header.Get("Retry-After")), fmt.Errorf("%w: status %d", shop.ErrUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, 0, fmt.Errorf("%w: status %d", shop.ErrUnavailable, resp.StatusCode)
	case err != nil || len(body) > maxBody:
		return nil, 0, fmt.Errorf("%w: bad response", shop.ErrUnavailable)
	}
	return body, 0, nil
}

func (f *Fetcher) retryAfter(header string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds >= 0 {
		return min(max(time.Duration(seconds)*time.Second, 100*time.Millisecond), maxRetryWait)
	}
	return f.retryWait
}

func (f *Fetcher) cached(path string) ([]byte, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	e, ok := f.cache[path]
	if !ok || time.Since(e.at) > f.ttl {
		delete(f.cache, path)
		return nil, false
	}
	return e.body, true
}

func (f *Fetcher) store(path string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.cache) >= maxCacheItems {
		for k, e := range f.cache {
			if time.Since(e.at) > f.ttl {
				delete(f.cache, k)
			}
		}
		if len(f.cache) >= maxCacheItems {
			f.cache = map[string]entry{}
		}
	}
	f.cache[path] = entry{at: time.Now(), body: body}
}

var errNoData = errors.New("page has no embedded data")

var nextDataOpen = []byte(`<script id="__NEXT_DATA__"`)

// NextData returns the JSON inside a Next.js page's __NEXT_DATA__ script.
func NextData(html []byte) ([]byte, error) {
	i := bytes.Index(html, nextDataOpen)
	if i < 0 {
		return nil, errNoData
	}
	rest := html[i+len(nextDataOpen):]
	start := bytes.IndexByte(rest, '>')
	if start < 0 {
		return nil, errNoData
	}
	rest = rest[start+1:]
	end := bytes.Index(rest, []byte("</script>"))
	if end < 0 {
		return nil, errNoData
	}
	return rest[:end], nil
}
