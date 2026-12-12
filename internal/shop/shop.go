// Package shop defines what a web shop is to the rest of the app: a client
// that searches, prices and describes listings, addressed by shop-qualified
// refs. Each shop is a registry code string; nothing here names a shop.
package shop

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

var (
	// ErrUnavailable means the shop could not be reached or answered badly.
	ErrUnavailable = errors.New("shop unavailable")
	// ErrNotFound means the shop has no such listing.
	ErrNotFound = errors.New("listing not found")
)

var codePattern = regexp.MustCompile(`^[a-z0-9-]{2,32}$`)

// ValidCode reports whether s can be a shop code.
func ValidCode(s string) bool { return codePattern.MatchString(s) }

// Ref names one listing in one shop. It is written "shop:id".
type Ref struct{ Shop, ID string }

// String returns "shop:id".
func (r Ref) String() string { return r.Shop + ":" + r.ID }

// IsZero reports whether r names nothing.
func (r Ref) IsZero() bool { return r.Shop == "" && r.ID == "" }

// ParseRef reads "shop:id".
func ParseRef(s string) (Ref, error) {
	shop, id, ok := strings.Cut(s, ":")
	if !ok || !ValidCode(shop) || id == "" || len(id) > 128 || strings.ContainsAny(id, " \t\r\n") {
		return Ref{}, errors.New("invalid listing ref")
	}
	return Ref{Shop: shop, ID: id}, nil
}

// MarshalJSON writes the ref as its "shop:id" string.
func (r Ref) MarshalJSON() ([]byte, error) { return json.Marshal(r.String()) }

// UnmarshalJSON reads a "shop:id" string.
func (r *Ref) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	ref, err := ParseRef(s)
	if err != nil {
		return err
	}
	*r = ref
	return nil
}

// Listing is a product as reported by a shop.
type Listing struct {
	Ref         Ref
	Title       string
	TitleEn     string // the English title, when the shop has one
	URL         string
	Image       string
	PriceTomans *int64 // nil when not sellable
	InStock     bool
}

// SpecRow is one line of a listing's specification table.
type SpecRow struct{ Group, Title, Value string }

// ProductSpecs is a listing's title and its specification table.
type ProductSpecs struct {
	Title string    // the shop's title, plus " / "+English title when both exist and differ
	Rows  []SpecRow // empty when the table is missing or unreadable
}

// Client is one shop. IDs are the shop's own listing ids, as text.
type Client interface {
	Code() string
	// ImageHosts lists the origins (https://host) the shop serves product
	// images from, for the Content-Security-Policy.
	ImageHosts() []string
	Search(ctx context.Context, query string) ([]Listing, error)
	Listing(ctx context.Context, id string) (Listing, error)
	// Specs returns the title and specification table. A missing or
	// unreadable table yields no rows, not an error.
	Specs(ctx context.Context, id string) (ProductSpecs, error)
}

// Options is what a shop's client factory gets from the configuration. An
// empty BaseURL means the client's own default.
type Options struct {
	BaseURL  string
	ProxyURL string // secret: may carry credentials
}
