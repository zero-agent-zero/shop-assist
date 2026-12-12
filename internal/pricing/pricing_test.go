package pricing

import (
	"errors"
	"strings"
	"testing"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

func ptr(v int64) *int64 { return &v }

func TestRefreshUsesNewPrice(t *testing.T) {
	now := time.Date(2026, 12, 6, 14, 5, 0, 0, time.UTC)
	q := Refresh(nil, shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: "7"}, Title: "Ryzen 5 7600", URL: "https://www.digikala.com/product/dkp-7/", PriceTomans: ptr(9_800_000), InStock: true}, now)
	if q.ListingID != "7" || q.PriceTomans == nil || *q.PriceTomans != 9_800_000 || !q.FetchedAt.Equal(now) || !q.CheckedAt.Equal(now) || !q.InStock {
		t.Fatalf("unexpected quote: %+v", q)
	}
	if q.Title != "Ryzen 5 7600" {
		t.Fatalf("title: %q", q.Title)
	}
}

func TestRefreshKeepsLastPriceWhenUnavailable(t *testing.T) {
	then := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now := then.Add(120 * time.Hour)
	prev := &builder.Offer{Shop: "digikala", ListingID: "7", Title: "Old", URL: "u", PriceTomans: ptr(9_500_000), FetchedAt: then, InStock: true, CheckedAt: then}
	q := Refresh(prev, shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: "7"}, InStock: false}, now)
	g := Gone(*prev, now)
	for name, c := range map[string]builder.Offer{"refresh": q, "gone": g} {
		if c.PriceTomans == nil || *c.PriceTomans != 9_500_000 || !c.FetchedAt.Equal(then) || c.InStock || !c.CheckedAt.Equal(now) {
			t.Fatalf("%s: unexpected quote: %+v", name, c)
		}
		if c.Title != "Old" || c.URL != "u" {
			t.Fatalf("%s: fallback fields lost: %+v", name, c)
		}
	}
}

func TestRefreshIgnoresPreviousForOtherProduct(t *testing.T) {
	then := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	prev := &builder.Offer{Shop: "digikala", ListingID: "7", PriceTomans: ptr(9_500_000), FetchedAt: then, InStock: true, CheckedAt: then}
	q := Refresh(prev, shop.Listing{Ref: shop.Ref{Shop: "digikala", ID: "8"}}, then.Add(time.Hour))
	if q.PriceTomans != nil {
		t.Fatalf("price carried over: %+v", q)
	}
}

func TestSignerRoundTripAndTamper(t *testing.T) {
	s := NewSigner(strings.Repeat("x", 32))
	q := builder.Offer{Shop: "digikala", ListingID: "7", Title: "Ryzen", PriceTomans: ptr(1), FetchedAt: time.Unix(1, 0).UTC(), CheckedAt: time.Unix(1, 0).UTC()}
	token := s.Sign(q)
	got, err := s.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if got.ListingID != "7" || got.Title != "Ryzen" || got.PriceTomans == nil || *got.PriceTomans != 1 || !got.FetchedAt.Equal(q.FetchedAt) || !got.CheckedAt.Equal(q.CheckedAt) || got.InStock {
		t.Fatalf("round trip mismatch: %+v", got)
	}

	parts := strings.Split(token, ".")
	flip := func(p string) string {
		b := []byte(p)
		if b[0] == 'A' {
			b[0] = 'B'
		} else {
			b[0] = 'A'
		}
		return string(b)
	}
	for name, bad := range map[string]string{
		"payload":   flip(parts[0]) + "." + parts[1],
		"signature": parts[0] + "." + flip(parts[1]),
		"other key": "",
		"empty":     "",
		"three":     "a.b.c",
		"huge":      strings.Repeat("a", 5000) + ".b",
	} {
		v := s
		if name == "other key" {
			v, bad = NewSigner(strings.Repeat("y", 32)), token
		}
		if _, err := v.Verify(bad); !errors.Is(err, ErrInvalidQuote) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}
