package postgres

import (
	"context"
	"slices"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
)

// PartOffers returns every stored offer of the part that holds the listing,
// cheapest in-stock first. Prices are as last seen, not live.
// An offer in another colour, joined before colours counted, is left out.
func (s *Store) PartOffers(ctx context.Context, ref shop.Ref) ([]builder.Offer, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT shop, listing_id, title, url, image, price_tomans, in_stock, coalesce(fetched_at, checked_at), checked_at
		FROM offers WHERE part_id=(SELECT part_id FROM offers WHERE shop=$1 AND listing_id=$2)
		ORDER BY (in_stock AND price_tomans IS NOT NULL) DESC, price_tomans, shop, listing_id
	`, ref.Shop, ref.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []builder.Offer{}
	for rows.Next() {
		var o builder.Offer
		if err := rows.Scan(&o.Shop, &o.ListingID, &o.Title, &o.URL, &o.Image, &o.PriceTomans, &o.InStock, &o.FetchedAt, &o.CheckedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var own []string
	for _, o := range out {
		if o.Shop == ref.Shop && o.ListingID == ref.ID {
			own = partkey.Colours(o.Title)
		}
	}
	return slices.DeleteFunc(out, func(o builder.Offer) bool { return partkey.ColoursDiffer(own, partkey.Colours(o.Title)) }), nil
}

// PartShops lists, for each stored listing, the shops that sell its part.
func (s *Store) PartShops(ctx context.Context, refs []shop.Ref) (map[shop.Ref][]string, error) {
	out := make(map[shop.Ref][]string, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	shops, ids := make([]string, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		shops[i], ids[i] = r.Shop, r.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT o.shop, o.listing_id, array_agg(DISTINCT x.shop ORDER BY x.shop)
		FROM offers o JOIN unnest($1::text[], $2::text[]) AS r(shop, listing_id) ON o.shop=r.shop AND o.listing_id=r.listing_id
		JOIN offers x ON x.part_id=o.part_id
		GROUP BY o.shop, o.listing_id`, shops, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref shop.Ref
		var codes []string
		if err := rows.Scan(&ref.Shop, &ref.ID, &codes); err != nil {
			return nil, err
		}
		out[ref] = codes
	}
	return out, rows.Err()
}
