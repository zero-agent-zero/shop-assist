// Package digikala is a small client for Digikala's public JSON API. It
// implements shop.Client.
package digikala

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/shop"
)

const (
	siteOrigin = "https://www.digikala.com"
	userAgent  = "Mozilla/5.0 (compatible; price-check)"
	maxBody    = 2 << 20
	// maxInFlight bounds concurrent requests to Digikala: a burst of product
	// pages (the interview reads a shortlist at once) gets 429 Too Many Requests.
	maxInFlight = 4
	// maxRetryWait caps how long a 429 is waited out before the one retry.
	maxRetryWait  = 2 * time.Second
	maxCacheItems = 500
)

// Code is the shop code of this client.
const Code = "digikala"

// Code returns the shop code.
func (c *Client) Code() string { return Code }

// ImageHosts lists the image origins of Digikala listings.
func (c *Client) ImageHosts() []string { return []string{"https://dkstatics-public.digikala.com"} }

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

	slots     chan struct{} // one per request in flight, at most maxInFlight
	retryWait time.Duration // wait before retrying a 429 without Retry-After
}

type cacheEntry struct {
	at       time.Time
	products []shop.Listing
	specs    shop.ProductSpecs // set on product entries ("p:" keys)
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
		case "http", "https":
		default:
			return nil, errors.New("digikala: unsupported proxy scheme")
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return &Client{
		base:      base.String(),
		http:      &http.Client{Transport: tr, Timeout: o.Timeout},
		ttl:       o.CacheTTL,
		cache:     map[string]cacheEntry{},
		slots:     make(chan struct{}, maxInFlight),
		retryWait: 700 * time.Millisecond,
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
	Specifications json.RawMessage `json:"specifications"`
	DefaultVariant struct {
		Price struct {
			SellingPrice int64 `json:"selling_price"`
		} `json:"price"`
	} `json:"default_variant"`
}

func (it item) toProduct() shop.Listing {
	p := shop.Listing{Ref: shop.Ref{Shop: Code, ID: strconv.FormatInt(it.ID, 10)}, Title: it.TitleFa, TitleEn: it.TitleEn}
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
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return fmt.Errorf("%w: %v", shop.ErrUnavailable, ctx.Err())
	}
	wait, err := c.fetch(ctx, path, v)
	if wait <= 0 {
		return err
	}
	// Digikala said 429: wait it out once, then try again.
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		return err
	}
	_, err = c.fetch(ctx, path, v)
	return err
}

// fetch makes one request. A positive wait means Digikala answered 429 and
// the request may be retried after it.
func (c *Client) fetch(ctx context.Context, path string, v any) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", shop.ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%w: request failed", shop.ErrUnavailable)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return 0, shop.ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return c.retryAfter(resp.Header.Get("Retry-After")), fmt.Errorf("%w: status %d", shop.ErrUnavailable, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		return 0, fmt.Errorf("%w: status %d", shop.ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(v); err != nil {
		return 0, fmt.Errorf("%w: bad response", shop.ErrUnavailable)
	}
	return 0, nil
}

// retryAfter reads a Retry-After header in seconds, capped at maxRetryWait;
// without one it is the client's default wait.
func (c *Client) retryAfter(header string) time.Duration {
	if seconds, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && seconds >= 0 {
		return min(max(time.Duration(seconds)*time.Second, 100*time.Millisecond), maxRetryWait)
	}
	return c.retryWait
}

func (c *Client) cached(key string) ([]shop.Listing, bool) {
	e, ok := c.cachedEntry(key)
	if !ok {
		return nil, false
	}
	return append([]shop.Listing(nil), e.products...), true
}

func (c *Client) cachedEntry(key string) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[key]
	if !ok || time.Since(e.at) > c.ttl {
		delete(c.cache, key)
		return cacheEntry{}, false
	}
	return e, true
}

func (c *Client) store(key string, ps []shop.Listing) {
	c.storeEntry(key, cacheEntry{products: ps})
}

func (c *Client) storeEntry(key string, entry cacheEntry) {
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
	entry.at = time.Now()
	entry.products = append([]shop.Listing(nil), entry.products...)
	c.cache[key] = entry
}

// Digikala's endpoints. The old /v1/search/ and /v2/product/{id}/ were
// retired in November 2026.
const (
	searchPath  = "/discovery/api/v2/search"
	productPath = "/product/v1/products/"
)

// searchBody is the search response: products sit in "product" widgets
// inside a "vertical_product_listing" widget, among widgets of other types.
type searchBody struct {
	Data struct {
		Widgets []struct {
			Type string `json:"type"`
			Data struct {
				Widgets []struct {
					Type string          `json:"type"`
					Data json.RawMessage `json:"data"`
				} `json:"widgets"`
			} `json:"data"`
		} `json:"widgets"`
	} `json:"data"`
}

// items returns the listed products in order, skipping other widgets and any
// product that does not decode.
func (b searchBody) items() []item {
	var out []item
	for _, w := range b.Data.Widgets {
		if w.Type != "vertical_product_listing" {
			continue
		}
		for _, iw := range w.Data.Widgets {
			var it item
			if iw.Type != "product" || json.Unmarshal(iw.Data, &it) != nil {
				continue
			}
			out = append(out, it)
		}
	}
	return out
}

// Search returns the first page of products matching query.
func (c *Client) Search(ctx context.Context, query string) ([]shop.Listing, error) {
	ps, _, err := c.SearchPage(ctx, query, 1)
	return ps, err
}

// SearchPage returns one page of products matching query.
func (c *Client) SearchPage(ctx context.Context, query string, page int) ([]shop.Listing, bool, error) {
	all, err := c.searchSite(ctx, query, shop.SitePage(page))
	if err != nil {
		return nil, false, err
	}
	ps, more := shop.PageOf(all, page)
	return ps, more, nil
}

// searchSite returns every product of one of Digikala's own result pages.
func (c *Client) searchSite(ctx context.Context, query string, page int) ([]shop.Listing, error) {
	number := strconv.Itoa(page)
	key := "s:" + number + ":" + query
	if ps, ok := c.cached(key); ok {
		return ps, nil
	}
	var body searchBody
	q := url.Values{"q": {query}, "page": {number}}
	if err := c.get(ctx, searchPath+"?"+q.Encode(), &body); err != nil {
		if errors.Is(err, shop.ErrNotFound) {
			return nil, fmt.Errorf("%w: search endpoint missing", shop.ErrUnavailable)
		}
		return nil, err
	}
	out := []shop.Listing{}
	for _, it := range body.items() {
		if it.ID <= 0 {
			continue
		}
		out = append(out, it.toProduct())
	}
	c.store(key, out)
	return out, nil
}

// fetchProduct returns one product and its spec table, sharing one cached
// fetch between Listing and Specs.
func (c *Client) fetchProduct(ctx context.Context, listingID string) (shop.Listing, shop.ProductSpecs, error) {
	id, err := strconv.ParseInt(listingID, 10, 64)
	if err != nil || id <= 0 {
		return shop.Listing{}, shop.ProductSpecs{}, shop.ErrNotFound
	}
	key := "p:" + strconv.FormatInt(id, 10)
	if e, ok := c.cachedEntry(key); ok && len(e.products) == 1 {
		sp := e.specs
		sp.Rows = slices.Clone(sp.Rows)
		return e.products[0], sp, nil
	}
	var body struct {
		Data struct {
			Product item `json:"product"`
		} `json:"data"`
	}
	if err := c.get(ctx, productPath+strconv.FormatInt(id, 10)+"/", &body); err != nil {
		return shop.Listing{}, shop.ProductSpecs{}, err
	}
	it := body.Data.Product
	if it.ID <= 0 {
		return shop.Listing{}, shop.ProductSpecs{}, shop.ErrNotFound
	}
	p := it.toProduct()
	sp := it.toSpecs()
	stored := sp
	stored.Rows = slices.Clone(sp.Rows)
	c.storeEntry(key, cacheEntry{products: []shop.Listing{p}, specs: stored})
	return p, sp, nil
}

// Listing returns one product by Digikala id (decimal text).
func (c *Client) Listing(ctx context.Context, id string) (shop.Listing, error) {
	p, _, err := c.fetchProduct(ctx, id)
	return p, err
}

// Specs returns a product's title and specification table. A missing or
// unreadable table yields no rows, not an error.
func (c *Client) Specs(ctx context.Context, id string) (shop.ProductSpecs, error) {
	_, sp, err := c.fetchProduct(ctx, id)
	return sp, err
}

const (
	maxSpecRows  = 80
	maxSpecValue = 300
)

func (it item) toSpecs() shop.ProductSpecs {
	sp := shop.ProductSpecs{Title: it.TitleFa}
	switch {
	case sp.Title == "":
		sp.Title = it.TitleEn
	case it.TitleEn != "" && it.TitleEn != it.TitleFa:
		sp.Title += " / " + it.TitleEn
	}
	sp.Rows = parseSpecRows(it.Specifications)
	return sp
}

// parseSpecRows reads the specification table, returning nothing when it is
// absent or not a list, and skipping any group, attribute or value that is
// malformed, so a bad table never breaks pricing.
func parseSpecRows(raw json.RawMessage) []shop.SpecRow {
	var groups []json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &groups) != nil {
		return nil
	}
	var rows []shop.SpecRow
	for _, rg := range groups {
		var g struct {
			Title      string            `json:"title"`
			Attributes []json.RawMessage `json:"attributes"`
		}
		if json.Unmarshal(rg, &g) != nil {
			continue
		}
		for _, ra := range g.Attributes {
			var a struct {
				Title  string          `json:"title"`
				Values json.RawMessage `json:"values"`
			}
			if json.Unmarshal(ra, &a) != nil {
				continue
			}
			title := strings.TrimSpace(a.Title)
			vals := specValues(a.Values)
			if title == "" || len(vals) == 0 {
				continue
			}
			value := strings.Join(vals, ", ")
			if r := []rune(value); len(r) > maxSpecValue {
				value = string(r[:maxSpecValue])
			}
			rows = append(rows, shop.SpecRow{Group: strings.TrimSpace(g.Title), Title: title, Value: value})
			if len(rows) == maxSpecRows {
				return rows
			}
		}
	}
	return rows
}

// specValues reads an attribute's values: a list of strings and numbers
// (other elements are skipped), or a single bare string or number.
func specValues(raw json.RawMessage) []string {
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		list = []json.RawMessage{raw}
	}
	var vals []string
	for _, rv := range list {
		var v string
		var num json.Number
		if json.Unmarshal(rv, &v) != nil {
			if json.Unmarshal(rv, &num) != nil {
				continue
			}
			v = num.String()
		}
		if v = strings.TrimSpace(v); v != "" {
			vals = append(vals, v)
		}
	}
	return vals
}
