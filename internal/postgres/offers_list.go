package postgres

import (
	"context"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// PartOffers returns every stored offer of the part that holds the listing,
// cheapest in-stock first. Prices are as last seen, not live.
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
	return out, rows.Err()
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

// SingleShopListings returns, per category, the cheapest listing of each of
// up to limit parts that one shop alone is known to sell and that were not
// compared for the given time, longest ago first. A part is returned again
// after lease unless PartsCompared reports it by then.
func (s *Store) SingleShopListings(ctx context.Context, every, lease time.Duration, limit int) (map[builder.Category][]shop.Listing, error) {
	rows, err := s.pool.Query(ctx, `
		WITH due AS (
			SELECT p.id FROM parts p
			WHERE p.matches_category AND (p.compared_at IS NULL OR p.compared_at < now() - make_interval(secs => $1))
				AND (SELECT count(DISTINCT shop) FROM offers WHERE part_id=p.id) = 1
			ORDER BY p.compared_at NULLS FIRST, p.seen_at DESC LIMIT $2
		), marked AS (
			UPDATE parts p SET compared_at=now() - make_interval(secs => $1) + make_interval(secs => $3) FROM due WHERE p.id=due.id RETURNING p.id, p.category, p.title_en
		)
		SELECT DISTINCT ON (m.id) m.category, m.title_en, o.shop, o.listing_id, o.title, o.url, o.image, o.price_tomans, o.in_stock
		FROM marked m JOIN offers o ON o.part_id=m.id
		ORDER BY m.id, o.in_stock DESC, o.price_tomans NULLS LAST, o.listing_id`, every.Seconds(), limit, lease.Seconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[builder.Category][]shop.Listing{}
	for rows.Next() {
		var category builder.Category
		var l shop.Listing
		if err := rows.Scan(&category, &l.TitleEn, &l.Ref.Shop, &l.Ref.ID, &l.Title, &l.URL, &l.Image, &l.PriceTomans, &l.InStock); err != nil {
			return nil, err
		}
		out[category] = append(out[category], l)
	}
	return out, rows.Err()
}

// PartsCompared records that the listings' parts were compared with the other
// shops' now.
func (s *Store) PartsCompared(ctx context.Context, refs []shop.Ref) error {
	if len(refs) == 0 {
		return nil
	}
	shops, ids := make([]string, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		shops[i], ids[i] = r.Shop, r.ID
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE parts SET compared_at=now() WHERE id IN (
			SELECT o.part_id FROM offers o JOIN unnest($1::text[], $2::text[]) AS r(shop, id) ON o.shop=r.shop AND o.listing_id=r.id)`, shops, ids)
	return err
}
