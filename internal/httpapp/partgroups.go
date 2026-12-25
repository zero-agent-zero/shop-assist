package httpapp

import (
	"cmp"
	"context"
	"slices"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
)

// partDescriber is implemented by a store that can describe stored parts.
type partDescriber interface {
	PartSummaries(ctx context.Context, ids []int64) (map[int64]builder.PartSummary, error)
}

// partOffer is one shop's offer inside a part result: the flat fields the
// picker shows plus the signed offer a build selection uses.
type partOffer struct {
	signedOffer
	Shop        string `json:"shop"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Image       string `json:"image,omitempty"`
	PriceTomans *int64 `json:"priceTomans"`
	InStock     bool   `json:"inStock"`
}

// partResult is one part with every shop's offer found for it.
type partResult struct {
	PartID         int64            `json:"partId,omitempty"`
	Category       builder.Category `json:"category,omitempty"`
	Title          string           `json:"title"`
	TitleEn        string           `json:"titleEn,omitempty"`
	Specs          *builder.Specs   `json:"specs,omitempty"`
	Offers         []partOffer      `json:"offers"`
	CheapestTomans *int64           `json:"cheapestTomans"`
}

// groupParts folds search results into parts. Listings already stored under
// one part share it; the rest join a group when their model key (read from
// the titles alone) or their title matches, else stand alone. Offers are sorted cheapest
// in-stock first, and so are the parts.
func groupParts(category builder.Category, listings []shop.Listing, offers []signedOffer, ids map[shop.Ref]int64, known map[int64]builder.PartSummary) []partResult {
	var parts []*partResult
	byID := map[int64]*partResult{}
	byKey := map[string]*partResult{}
	byTitle := map[string]*partResult{}
	for i, l := range listings {
		offer := offers[i]
		key := partkey.Key("search", "", l.TitleEn, l.Title)
		var part *partResult
		if id := ids[l.Ref]; id != 0 {
			part = byID[id]
		}
		if part == nil && key != "" {
			part = byKey[key]
		}
		title := partkey.TitleKey(l.Title)
		if part == nil && title != "" {
			// Parts stored apart because their specs disagree stay apart.
			if twin := byTitle[title]; twin != nil && !specsConflict(twin.Specs, known[ids[l.Ref]].Specs) {
				part = twin
			}
		}
		if part == nil {
			// Shops word a title differently ("پاور" and "منبع تغذیه"). The store
			// joins such parts too, but a comparison must not need it to work.
			part = sameProduct(category, parts, l, known[ids[l.Ref]].Specs)
		}
		if part == nil {
			part = &partResult{PartID: ids[l.Ref], Title: l.Title, TitleEn: l.TitleEn, Offers: []partOffer{}}
			if s, ok := known[part.PartID]; ok && part.PartID != 0 {
				part.Category, part.Specs = s.Category, &s.Specs
				part.Title, part.TitleEn = cmp.Or(s.Title, l.Title), cmp.Or(s.TitleEn, l.TitleEn)
			}
			parts = append(parts, part)
		}
		if part.PartID == 0 && ids[l.Ref] != 0 {
			part.PartID = ids[l.Ref]
		}
		if part.PartID != 0 {
			byID[part.PartID] = part
		}
		if key != "" {
			byKey[key] = part
		}
		if title != "" {
			byTitle[title] = part
		}
		o := offer.Offer
		part.Offers = append(part.Offers, partOffer{signedOffer: offer, Shop: o.Shop, Title: o.Title, URL: o.URL,
			Image: o.Image, PriceTomans: o.PriceTomans, InStock: o.InStock})
	}
	out := make([]partResult, 0, len(parts))
	for _, p := range parts {
		slices.SortStableFunc(p.Offers, func(a, b partOffer) int { return comparePrice(a.PriceTomans, a.InStock, b.PriceTomans, b.InStock) })
		if first := p.Offers[0]; first.InStock && first.PriceTomans != nil {
			p.CheapestTomans = first.PriceTomans
		}
		out = append(out, *p)
	}
	slices.SortStableFunc(out, func(a, b partResult) int {
		return comparePrice(a.CheapestTomans, a.CheapestTomans != nil, b.CheapestTomans, b.CheapestTomans != nil)
	})
	return out
}

// sameProduct returns the part another shop's listing surely names too.
func sameProduct(category builder.Category, parts []*partResult, l shop.Listing, specs builder.Specs) *partResult {
	if !builder.ValidCategory(category) {
		return nil
	}
	title := partkey.Title{Fa: l.Title, En: l.TitleEn}
	for _, p := range parts {
		for _, o := range p.Offers {
			if o.Shop != l.Ref.Shop && !specsConflict(p.Specs, specs) &&
				partkey.Compare(category, partkey.Title{Fa: o.Title}, title) == partkey.Same {
				return p
			}
		}
	}
	return nil
}

func specsConflict(a *builder.Specs, b builder.Specs) bool {
	return a != nil && partkey.Conflict(*a, b)
}

// comparePrice orders sellable in-stock prices first, cheapest first.
func comparePrice(ap *int64, aStock bool, bp *int64, bStock bool) int {
	a, b := aStock && ap != nil, bStock && bp != nil
	switch {
	case a && b:
		return cmp.Compare(*ap, *bp)
	case a:
		return -1
	case b:
		return 1
	}
	return 0
}
