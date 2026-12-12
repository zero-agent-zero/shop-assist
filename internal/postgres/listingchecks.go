package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// ListingVerdicts returns the stored AI verdicts of the listings for the
// category; listings never checked are absent.
func (s *Store) ListingVerdicts(ctx context.Context, category builder.Category, refs []shop.Ref) (map[shop.Ref]bool, error) {
	out := make(map[shop.Ref]bool, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	shops := make([]string, len(refs))
	ids := make([]string, len(refs))
	for i, ref := range refs {
		shops[i], ids[i] = ref.Shop, ref.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.shop, c.listing_id, c.matches
		FROM listing_checks c JOIN unnest($2::text[], $3::text[]) AS r(shop, listing_id)
			ON c.shop=r.shop AND c.listing_id=r.listing_id
		WHERE c.category=$1
	`, string(category), shops, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref shop.Ref
		var ok bool
		if err := rows.Scan(&ref.Shop, &ref.ID, &ok); err != nil {
			return nil, err
		}
		out[ref] = ok
	}
	return out, rows.Err()
}

// SaveListingVerdicts stores AI verdicts, replacing older ones.
func (s *Store) SaveListingVerdicts(ctx context.Context, category builder.Category, verdicts map[shop.Ref]bool) error {
	batch := &pgx.Batch{}
	for ref, ok := range verdicts {
		if ref.IsZero() {
			continue
		}
		batch.Queue(`
			INSERT INTO listing_checks(shop, listing_id, category, matches) VALUES($1,$2,$3,$4)
			ON CONFLICT (shop, listing_id, category) DO UPDATE SET matches=EXCLUDED.matches, checked_at=now()
		`, ref.Shop, ref.ID, string(category), ok)
	}
	if batch.Len() == 0 {
		return nil
	}
	return s.pool.SendBatch(ctx, batch).Close()
}
