// Package technolife is a client for technolife.com, a Next.js shop. It reads
// the page data each page embeds for the browser (__NEXT_DATA__) and
// implements shop.Client.
package technolife

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"shop-assist/internal/shop"
	"shop-assist/internal/shop/page"
)

const (
	// Code is the shop code of this client.
	Code = "technolife"
	// DefaultBaseURL is the shop's site.
	DefaultBaseURL = "https://www.technolife.com"

	userAgent = "Mozilla/5.0 (compatible; price-check)"
	idPrefix  = "TLP-"
)

// Options configures a Client.
type Options struct {
	BaseURL  string // default DefaultBaseURL
	ProxyURL string // optional
}

// Client reads Technolife's pages.
type Client struct {
	pages *page.Fetcher
	base  string
}

// New builds a Client.
func New(o Options) (*Client, error) {
	if o.BaseURL == "" {
		o.BaseURL = DefaultBaseURL
	}
	f, err := page.New(page.Options{Name: Code, BaseURL: o.BaseURL, ProxyURL: o.ProxyURL, UserAgent: userAgent})
	if err != nil {
		return nil, err
	}
	return &Client{pages: f, base: f.Base()}, nil
}

// Code returns the shop code.
func (c *Client) Code() string { return Code }

// ImageHosts lists the site's own origin: product images are served from it.
func (c *Client) ImageHosts() []string {
	if u, err := url.Parse(c.base); err == nil {
		return []string{u.Scheme + "://" + u.Host}
	}
	return nil
}

type dehydrated struct {
	Props struct {
		PageProps struct {
			IsUnavailable   bool `json:"isUnavailable"`
			DehydratedState struct {
				Queries []struct {
					QueryKey []json.RawMessage `json:"queryKey"`
					State    struct {
						Data json.RawMessage `json:"data"`
					} `json:"state"`
				} `json:"queries"`
			} `json:"dehydratedState"`
		} `json:"pageProps"`
	} `json:"props"`
}

// queryData returns the data of the first query whose key matches.
func (d dehydrated) queryData(match func(key []json.RawMessage) bool) (json.RawMessage, bool) {
	for _, q := range d.Props.PageProps.DehydratedState.Queries {
		if match(q.QueryKey) && len(q.State.Data) > 0 {
			return q.State.Data, true
		}
	}
	return nil, false
}

func (c *Client) data(ctx context.Context, path string) (dehydrated, error) {
	html, err := c.pages.Get(ctx, path)
	if err != nil {
		return dehydrated{}, err
	}
	raw, err := page.NextData(html)
	var d dehydrated
	if err != nil || json.Unmarshal(raw, &d) != nil {
		return dehydrated{}, fmt.Errorf("%w: unreadable page", shop.ErrUnavailable)
	}
	return d, nil
}

func keyIs(key []json.RawMessage, first string) bool {
	var s string
	return len(key) > 0 && json.Unmarshal(key[0], &s) == nil && s == first
}

// isQuery reports whether a "content" query key names the GraphQL query.
func isQuery(key []json.RawMessage, name string) bool {
	if !keyIs(key, "content") || len(key) < 2 {
		return false
	}
	var q struct {
		Query struct {
			Name string `json:"__name"`
		} `json:"query"`
	}
	return json.Unmarshal(key[1], &q) == nil && q.Query.Name == name
}

type searchItem struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	NormalPrice     int64  `json:"normal_price"`
	DiscountedPrice int64  `json:"discounted_price"`
	Available       int64  `json:"available"`
	Image           string `json:"image"`
}

// Search returns the first page of listings matching query.
func (c *Client) Search(ctx context.Context, query string) ([]shop.Listing, error) {
	ls, _, err := c.SearchPage(ctx, query, 1)
	return ls, err
}

// SearchPage returns one page of listings matching query.
func (c *Client) SearchPage(ctx context.Context, query string, page int) ([]shop.Listing, bool, error) {
	all, err := c.searchSite(ctx, query, shop.SitePage(page))
	if err != nil {
		return nil, false, err
	}
	ls, more := shop.PageOf(all, page)
	return ls, more, nil
}

// searchSite returns every listing of one of the site's own result pages.
func (c *Client) searchSite(ctx context.Context, query string, page int) ([]shop.Listing, error) {
	path := "/product/list/search?keywords=" + url.QueryEscape(query)
	if page > 1 {
		path += "&page=" + strconv.Itoa(page)
	}
	d, err := c.data(ctx, path)
	if page > 1 && errors.Is(err, shop.ErrNotFound) {
		return nil, nil // past the last page
	}
	if err != nil {
		return nil, err
	}
	raw, ok := d.queryData(func(k []json.RawMessage) bool { return keyIs(k, "search") })
	if !ok {
		return nil, fmt.Errorf("%w: no search results in page", shop.ErrUnavailable)
	}
	// The first page comes as one page of an endless list; every page after it
	// as the results themselves.
	var data struct {
		Pages []struct {
			Results []searchItem `json:"results"`
		} `json:"pages"`
		Results []searchItem `json:"results"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return nil, fmt.Errorf("%w: bad search results", shop.ErrUnavailable)
	}
	out := []shop.Listing{}
	results := data.Results
	if len(data.Pages) > 0 {
		results = data.Pages[0].Results
	}
	for _, it := range results {
		id, ok := listingID(it.Code)
		if !ok || it.Name == "" {
			continue
		}
		l := shop.Listing{Ref: shop.Ref{Shop: Code, ID: id}, Title: it.Name, URL: c.base + "/product-" + id,
			Image: c.absolute(it.Image)}
		l.PriceTomans, l.InStock = tomans(cmpPrice(it.DiscountedPrice, it.NormalPrice), it.Available)
		out = append(out, l)
	}
	return out, nil
}

func listingID(code string) (string, bool) {
	id := strings.TrimPrefix(code, idPrefix)
	n, err := strconv.ParseInt(id, 10, 64)
	return id, id != code && err == nil && n > 0
}

func cmpPrice(discounted, normal int64) int64 {
	if discounted > 0 {
		return discounted
	}
	return normal
}

// tomans checks the page's price, already in tomans (the site labels it
// تومان); a listing that is not
// available, or has no price, is not sellable.
func tomans(price, available int64) (*int64, bool) {
	t := price
	if available <= 0 || t <= 0 {
		return nil, false
	}
	return &t, true
}

func (c *Client) absolute(path string) string {
	switch {
	case path == "":
		return ""
	case strings.HasPrefix(path, "http://"), strings.HasPrefix(path, "https://"):
		return path
	}
	return c.base + "/" + strings.TrimLeft(path, "/")
}

type sellerItem struct {
	Price           int64 `json:"price"`
	DiscountedPrice int64 `json:"discounted_price"`
	Available       int64 `json:"available"`
}

type productPage struct {
	ProductInfo struct {
		Title     string `json:"title"`
		Model     string `json:"model"`
		SubImages []struct {
			Image string `json:"image"`
		} `json:"sub_images"`
		ColorItems []struct {
			Image struct {
				Image string `json:"image"`
			} `json:"image"`
		} `json:"color_items"`
	} `json:"product_info"`
	SellerItems []struct {
		SellerItems []sellerItem `json:"seller_items"`
	} `json:"seller_items_component"`
	Configurations []struct {
		Title string `json:"title"`
		Info  []struct {
			Item  string `json:"item"`
			Value string `json:"value"`
		} `json:"info"`
	} `json:"configurations_component"`
}

func (c *Client) product(ctx context.Context, id string) (productPage, error) {
	if _, ok := listingID(idPrefix + id); !ok {
		return productPage{}, shop.ErrNotFound
	}
	d, err := c.data(ctx, "/product-"+id)
	if err != nil {
		return productPage{}, err
	}
	raw, ok := d.queryData(func(k []json.RawMessage) bool { return isQuery(k, "get_product_page") })
	var p productPage
	if d.Props.PageProps.IsUnavailable || !ok {
		return productPage{}, shop.ErrNotFound
	}
	if json.Unmarshal(raw, &p) != nil || p.ProductInfo.Title == "" {
		return productPage{}, fmt.Errorf("%w: bad product page", shop.ErrUnavailable)
	}
	return p, nil
}

// Listing returns the live price and stock of one listing: the cheapest
// available seller's price.
func (c *Client) Listing(ctx context.Context, id string) (shop.Listing, error) {
	p, err := c.product(ctx, id)
	if err != nil {
		return shop.Listing{}, err
	}
	l := shop.Listing{Ref: shop.Ref{Shop: Code, ID: id}, Title: p.ProductInfo.Title, TitleEn: p.ProductInfo.Model,
		URL: c.base + "/product-" + id}
	switch {
	case len(p.ProductInfo.SubImages) > 0:
		l.Image = c.absolute(p.ProductInfo.SubImages[0].Image)
	case len(p.ProductInfo.ColorItems) > 0:
		l.Image = c.absolute(p.ProductInfo.ColorItems[0].Image.Image)
	}
	var best int64
	for _, group := range p.SellerItems {
		for _, s := range group.SellerItems {
			if price := cmpPrice(s.DiscountedPrice, s.Price); s.Available > 0 && price > 0 && (best == 0 || price < best) {
				best = price
			}
		}
	}
	l.PriceTomans, l.InStock = tomans(best, 1)
	return l, nil
}

// Specs returns the title and the configuration table. A page without a
// table yields no rows.
func (c *Client) Specs(ctx context.Context, id string) (shop.ProductSpecs, error) {
	p, err := c.product(ctx, id)
	if err != nil {
		return shop.ProductSpecs{}, err
	}
	out := shop.ProductSpecs{Title: p.ProductInfo.Title}
	if en := strings.TrimSpace(p.ProductInfo.Model); en != "" && en != out.Title {
		out.Title += " / " + en
	}
	for _, group := range p.Configurations {
		for _, row := range group.Info {
			item, value := strings.TrimSpace(row.Item), strings.TrimSpace(row.Value)
			if item == "" || value == "" {
				continue
			}
			out.Rows = append(out.Rows, shop.SpecRow{Group: strings.TrimSpace(group.Title), Title: item, Value: value})
		}
	}
	return out, nil
}
