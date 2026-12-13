package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
)

// MatchPair is two listings in the order they are stored: A is the smaller
// "shop:id".
type MatchPair struct{ A, B shop.Ref }

// OrderedPair returns the pair of x and y in stored order.
func OrderedPair(x, y shop.Ref) MatchPair {
	if y.String() < x.String() {
		x, y = y, x
	}
	return MatchPair{A: x, B: y}
}

// ListingMatches returns the stored verdicts of the pairs; pairs never asked
// about are absent.
func (s *Store) ListingMatches(ctx context.Context, pairs []MatchPair) (map[MatchPair]bool, error) {
	out := make(map[MatchPair]bool, len(pairs))
	if len(pairs) == 0 {
		return out, nil
	}
	sa, la, sb, lb := make([]string, len(pairs)), make([]string, len(pairs)), make([]string, len(pairs)), make([]string, len(pairs))
	for i, p := range pairs {
		sa[i], la[i], sb[i], lb[i] = p.A.Shop, p.A.ID, p.B.Shop, p.B.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT m.shop_a, m.listing_a, m.shop_b, m.listing_b, m.same
		FROM listing_matches m JOIN unnest($1::text[], $2::text[], $3::text[], $4::text[]) AS r(sa, la, sb, lb)
			ON m.shop_a=r.sa AND m.listing_a=r.la AND m.shop_b=r.sb AND m.listing_b=r.lb
	`, sa, la, sb, lb)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p MatchPair
		var same bool
		if err := rows.Scan(&p.A.Shop, &p.A.ID, &p.B.Shop, &p.B.ID, &same); err != nil {
			return nil, err
		}
		out[p] = same
	}
	return out, rows.Err()
}

// SaveListingMatches stores verdicts, replacing older ones.
func (s *Store) SaveListingMatches(ctx context.Context, verdicts map[MatchPair]bool) error {
	batch := &pgx.Batch{}
	for p, same := range verdicts {
		batch.Queue(`
			INSERT INTO listing_matches(shop_a, listing_a, shop_b, listing_b, same) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT (shop_a, listing_a, shop_b, listing_b) DO UPDATE SET same=EXCLUDED.same, checked_at=now()
		`, p.A.Shop, p.A.ID, p.B.Shop, p.B.ID, same)
	}
	if batch.Len() == 0 {
		return nil
	}
	return s.pool.SendBatch(ctx, batch).Close()
}

// MergeListingParts joins the parts holding the two listings into one, so
// their offers are compared. It does nothing when a listing is not stored,
// both already share a part, the parts are of different categories, or their
// stored specs or colours disagree (a wrong merge is worse than a missed one). It
// reports whether the parts were joined.
func (s *Store) MergeListingParts(ctx context.Context, a, b shop.Ref) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	type row struct {
		id       int64
		category builder.Category
		specs    builder.Specs
		parser   int
	}
	load := func(ref shop.Ref) (row, bool, error) {
		var r row
		err := tx.QueryRow(ctx, `SELECT p.id, p.category, p.specs, p.parser_version FROM offers o JOIN parts p ON p.id=o.part_id
			WHERE o.shop=$1 AND o.listing_id=$2`, ref.Shop, ref.ID).Scan(&r.id, &r.category, &r.specs, &r.parser)
		if errors.Is(err, pgx.ErrNoRows) {
			return r, false, nil
		}
		return r, err == nil, err
	}
	x, okx, err := load(a)
	if err != nil || !okx {
		return false, err
	}
	y, oky, err := load(b)
	if err != nil || !oky {
		return false, err
	}
	if x.id == y.id || x.category != y.category || partkey.Conflict(x.specs, y.specs) {
		return false, nil
	}
	if differ, err := partsDifferInColour(ctx, tx, x.id, y.id); err != nil || differ {
		return false, err
	}
	// Keep the part that holds a spec read, else the older one.
	winner, loser := x, y
	if (y.parser > 0 && x.parser == 0) || (y.parser == x.parser && y.id < x.id) {
		winner, loser = y, x
	}
	// The winner keeps its own values; fields only the loser knows are added.
	if _, err := tx.Exec(ctx, `UPDATE parts w SET
			specs = l.specs || w.specs,
			field_sources = l.field_sources || w.field_sources,
			ai_fields = w.ai_fields || ARRAY(SELECT f FROM unnest(l.ai_fields) AS a(f) WHERE NOT (w.specs ? f) AND NOT (f=ANY(w.ai_fields)))
		FROM parts l WHERE w.id=$1 AND l.id=$2`, winner.id, loser.id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE offers SET part_id=$1 WHERE part_id=$2`, winner.id, loser.id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE build_selections SET part_id=$1 WHERE part_id=$2`, winner.id, loser.id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM parts WHERE id=$1`, loser.id); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// partsDifferInColour reports whether some listing of part a names another
// colour than some listing of part b.
func partsDifferInColour(ctx context.Context, tx pgx.Tx, a, b int64) (bool, error) {
	rows, err := tx.Query(ctx, `SELECT part_id, title FROM offers WHERE part_id IN ($1,$2)
		UNION ALL SELECT id, title_en FROM parts WHERE id IN ($1,$2)`, a, b)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	named := map[int64][][]string{}
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return false, err
		}
		named[id] = append(named[id], partkey.Colours(title))
	}
	for _, x := range named[a] {
		for _, y := range named[b] {
			if partkey.ColoursDiffer(x, y) {
				return true, rows.Err()
			}
		}
	}
	return false, rows.Err()
}

// splitByColour moves a listing out of a part that holds another colour,
// joined before colours counted. The new part keeps the specs, which a colour
// does not change, and the saved builds that chose this listing. It returns
// the part that now holds the listing.
func splitByColour(ctx context.Context, tx pgx.Tx, id int64, l shop.Listing) (int64, error) {
	own := partkey.Colours(l.Title, l.TitleEn)
	if len(own) == 0 {
		return id, nil
	}
	rows, err := tx.Query(ctx, `SELECT title FROM offers WHERE part_id=$1 AND NOT (shop=$2 AND listing_id=$3)
		ORDER BY shop, listing_id`, id, l.Ref.Shop, l.Ref.ID)
	if err != nil {
		return 0, err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, err
	}
	other := ""
	for _, title := range others {
		if partkey.ColoursDiffer(own, partkey.Colours(title)) {
			other = title
			break
		}
	}
	if other == "" {
		return id, nil
	}
	var created int64
	if err := tx.QueryRow(ctx, `INSERT INTO parts(category,brand,title,title_en,specs,field_sources,source_url,ai_fields,
			matches_category,model,parser_version,read_at,table_read_at,web_miss_at,web_miss_key)
		SELECT category,brand,$2,$3,specs,field_sources,source_url,ai_fields,
			matches_category,model,parser_version,read_at,table_read_at,web_miss_at,web_miss_key
		FROM parts WHERE id=$1 RETURNING id`, id, l.Title, l.TitleEn).Scan(&created); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE offers SET part_id=$3 WHERE shop=$1 AND listing_id=$2`, l.Ref.Shop, l.Ref.ID, created); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE build_selections SET part_id=$4
		WHERE part_id=$1 AND offer->>'shop'=$2 AND offer->>'listingId'=$3`, id, l.Ref.Shop, l.Ref.ID, created); err != nil {
		return 0, err
	}
	// The old part's names and key may be this listing's.
	_, err = tx.Exec(ctx, `UPDATE parts SET title=$2, title_en='', model_key=NULL WHERE id=$1`, id, other)
	return created, err
}
