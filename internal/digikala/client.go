// Package digikala is a small client for Digikala's public JSON API. It
// implements pricing.PriceSource.
package digikala

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/pricing"
)

const (
	siteOrigin    = "https://www.digikala.com"
	userAgent     = "Mozilla/5.0 (compatible; price-check)"
	maxBody       = 2 << 20
	maxResults    = 12
	maxCacheItems = 500
)

// Options configures a Client.
type Options struct {
	BaseURL  string        // e.g. https://api.digikala.com
	ProxyURL string        // optional
	Timeout  time.Duration // default 8s
	CacheTTL time.Duration // default 2m
}

// Client talks to Digikala and caches results briefly.
type Client struct {
	base string
	http *http.Client
	ttl  time.Duration

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	at       time.Time
	products []pricing.Product
}

// New builds a Client.
func New(o Options) (*Client, error) {
	base, err := url.Parse(strings.TrimRight(o.BaseURL, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, errors.New("digikala: invalid base URL")
	}
	if o.Timeout <= 0 {
		o.Timeout = 8 * time.Second
	}
	if o.CacheTTL <= 0 {
		o.CacheTTL = 2 * time.Minute
	}
	tr := &http.Transport{}
	if o.ProxyURL != "" {
		pu, err := url.Parse(o.ProxyURL)
		if err != nil || pu.Host == "" {
			return nil, errors.New("digikala: invalid proxy URL")
		}
		switch pu.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return nil, errors.New("digikala: unsupported proxy scheme")
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &Client{
		base:  base.String(),
		http:  &http.Client{Transport: tr, Timeout: o.Timeout},
		ttl:   o.CacheTTL,
		cache: map[string]cacheEntry{},
	}, nil
}

type item struct {
	ID      int64  `json:"id"`
	TitleFa string `json:"title_fa"`
	TitleEn string `json:"title_en"`
	URL     struct {
		URI string `json:"uri"`
	} `json:"url"`
	Status string `json:"status"`
	Images struct {
		Main struct {
			URL []string `json:"url"`
		} `json:"main"`
	} `json:"images"`
	DefaultVariant struct {
		Price struct {
			SellingPrice int64 `json:"selling_price"`
		} `json:"price"`
	} `json:"default_variant"`
}

func (it item) toProduct() pricing.Product {
	p := pricing.Product{ID: it.ID, Title: it.TitleFa}
	if p.Title == "" {
		p.Title = it.TitleEn
	}
	if u := it.URL.URI; u != "" {
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
			p.URL = u
		} else {
			p.URL = siteOrigin + "/" + strings.TrimLeft(u, "/")
		}
	}
	if len(it.Images.Main.URL) > 0 {
		p.Image = it.Images.Main.URL[0]
	}
	if rials := it.DefaultVariant.Price.SellingPrice; it.Status == "marketable" && rials > 0 {
		t := rials / 10
		if t > 0 {
			p.PriceTomans = &t
			p.InStock = true
		}
	}
	return p
}

// get fetches path and decodes the JSON body into v.
func (c *Client) get(ctx context.Context, path string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return fmt.Errorf("%w: %v", pricing.ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: request failed", pricing.ErrUnavailable)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return pricing.ErrNotFound
	case resp.StatusCode != http.StatusOK:
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return fmt.Errorf("%w: status %d", pricing.ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return fmt.Errorf("%w: bad response", pricing.ErrUnavailable)
	}
	return nil
}

func (c *Client) cached(key string) ([]pricing.Product, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[key]
	if !ok || time.Since(e.at) > c.ttl {
		delete(c.cache, key)
		return nil, false
	}
	return append([]pricing.Product(nil), e.products...), true
}

func (c *Client) store(key string, ps []pricing.Product) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) >= maxCacheItems {
		for k, e := range c.cache {
			if time.Since(e.at) > c.ttl {
				delete(c.cache, k)
			}
		}
		if len(c.cache) >= maxCacheItems {
			c.cache = map[string]cacheEntry{}
		}
	}
	c.cache[key] = cacheEntry{at: time.Now(), products: append([]pricing.Product(nil), ps...)}
}

// Search returns up to 12 products matching query.
func (c *Client) Search(ctx context.Context, query string) ([]pricing.Product, error) {
	key := "s:" + query
	if ps, ok := c.cached(key); ok {
		return ps, nil
	}
	var body struct {
		Data struct {
			Products []item `json:"products"`
		} `json:"data"`
	}
	q := url.Values{"q": {query}, "page": {"1"}}
	if err := c.get(ctx, "/v1/search/?"+q.Encode(), &body); err != nil {
		if errors.Is(err, pricing.ErrNotFound) {
			return nil, fmt.Errorf("%w: search endpoint missing", pricing.ErrUnavailable)
		}
		return nil, err
	}
	out := []pricing.Product{}
	for _, it := range body.Data.Products {
		if it.ID <= 0 {
			continue
		}
		out = append(out, it.toProduct())
		if len(out) == maxResults {
			break
		}
	}
	c.store(key, out)
	return out, nil
}

// Product returns one product by Digikala id.
func (c *Client) Product(ctx context.Context, id int64) (pricing.Product, error) {
	key := "p:" + strconv.FormatInt(id, 10)
	if ps, ok := c.cached(key); ok && len(ps) == 1 {
		return ps[0], nil
	}
	var body struct {
		Data struct {
			Product item `json:"product"`
		} `json:"data"`
	}
	if err := c.get(ctx, "/v2/product/"+strconv.FormatInt(id, 10)+"/", &body); err != nil {
		return pricing.Product{}, err
	}
	if body.Data.Product.ID <= 0 {
		return pricing.Product{}, pricing.ErrNotFound
	}
	p := body.Data.Product.toProduct()
	c.store(key, []pricing.Product{p})
	return p, nil
}
