package shop

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// SearchTimeout bounds each shop's share of a fan-out search.
const SearchTimeout = 8 * time.Second

// Registry holds the enabled shops by code.
type Registry struct {
	clients map[string]Client
	timeout time.Duration
}

// NewRegistry builds a registry from clients; a duplicate code is an error.
func NewRegistry(clients ...Client) (*Registry, error) {
	r := &Registry{clients: map[string]Client{}, timeout: SearchTimeout}
	for _, c := range clients {
		if _, dup := r.clients[c.Code()]; dup {
			return nil, fmt.Errorf("shop %q registered twice", c.Code())
		}
		r.clients[c.Code()] = c
	}
	return r, nil
}

// Codes lists the enabled shop codes, sorted.
func (r *Registry) Codes() []string {
	out := make([]string, 0, len(r.clients))
	for code := range r.clients {
		out = append(out, code)
	}
	sort.Strings(out)
	return out
}

// ImageHosts lists the image origins of every enabled shop, sorted, no repeats.
func (r *Registry) ImageHosts() []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range r.clients {
		for _, h := range c.ImageHosts() {
			if h != "" && !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Has reports whether code is an enabled shop.
func (r *Registry) Has(code string) bool {
	_, ok := r.clients[code]
	return ok
}

func (r *Registry) client(code string) (Client, error) {
	c, ok := r.clients[code]
	if !ok {
		return nil, fmt.Errorf("%w: no shop %q", ErrNotFound, code)
	}
	return c, nil
}

// Search asks every shop at once, each within its own timeout. It returns the
// listings of the shops that answered, in shop-code order, and the codes of
// the shops that failed (sorted). A shop with no results is not a failure.
func (r *Registry) Search(ctx context.Context, query string) ([]Listing, []string) {
	found, failed, _ := r.SearchPage(ctx, query, 1)
	return found, failed
}

// SearchPage is Search for one page of results, counted from 1; more reports
// whether any shop may have another page. A shop that cannot page takes part
// in the first page only.
func (r *Registry) SearchPage(ctx context.Context, query string, page int) (found []Listing, failedShops []string, more bool) {
	codes := r.Codes()
	results := make([][]Listing, len(codes))
	next := make([]bool, len(codes))
	failed := make([]bool, len(codes))
	var wg sync.WaitGroup
	for i, code := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, r.timeout)
			defer cancel()
			var ls []Listing
			var err error
			if pager, ok := r.clients[code].(Pager); ok {
				ls, next[i], err = pager.SearchPage(cctx, query, page)
			} else if page == 1 {
				ls, err = r.clients[code].Search(cctx, query)
			}
			if err != nil {
				failed[i] = true
				return
			}
			results[i] = ls
		}()
	}
	wg.Wait()
	for i, code := range codes {
		if failed[i] {
			failedShops = append(failedShops, code)
			continue
		}
		found = append(found, results[i]...)
		more = more || next[i]
	}
	return found, failedShops, more
}

// SearchShop asks one shop alone, within the usual timeout.
func (r *Registry) SearchShop(ctx context.Context, code, query string) ([]Listing, error) {
	c, err := r.client(code)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	return c.Search(ctx, query)
}

// Listing fetches one listing from the shop its ref names.
func (r *Registry) Listing(ctx context.Context, ref Ref) (Listing, error) {
	c, err := r.client(ref.Shop)
	if err != nil {
		return Listing{}, err
	}
	l, err := c.Listing(ctx, ref.ID)
	l.Ref = ref
	return l, err
}

// Specs fetches one listing's specification table.
func (r *Registry) Specs(ctx context.Context, ref Ref) (ProductSpecs, error) {
	c, err := r.client(ref.Shop)
	if err != nil {
		return ProductSpecs{}, err
	}
	return c.Specs(ctx, ref.ID)
}
