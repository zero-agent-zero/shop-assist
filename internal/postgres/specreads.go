package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

// CachedSpecRead returns the stored specs of the part the listing's offer
// belongs to, when that part is in the category.
func (s *Store) CachedSpecRead(ctx context.Context, ref shop.Ref, category builder.Category) (specread.Cached, bool, error) {
	read := specread.Cached{Ref: ref, Category: category}
	err := s.pool.QueryRow(ctx, `
		SELECT p.specs,p.ai_fields,p.matches_category,p.model,p.parser_version,p.read_at,p.title,p.title_en,p.field_sources,p.source_url,
			p.web_miss_at,p.web_miss_key,p.table_read_at
		FROM offers o JOIN parts p ON p.id=o.part_id
		WHERE o.shop=$1 AND o.listing_id=$2 AND p.category=$3 AND p.parser_version>0
	`, ref.Shop, ref.ID, category).Scan(&read.Specs, &read.AIFields, &read.MatchesCategory, &read.Model, &read.ParserVersion,
		&read.ReadAt, &read.Title, &read.TitleEn, &read.FieldSources, &read.SourceURL,
		&read.WebMissAt, &read.WebMissKey, &read.TableReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return specread.Cached{}, false, nil
	}
	if err != nil {
		return specread.Cached{}, false, err
	}
	return read, true, nil
}

// partFor returns the part holding the listing's offer in category. A listing
// with no offer, or whose offer sits in another category, gets a new part of
// its own (and a placeholder offer when it has none), so each listing is in
// exactly one part.
func partFor(ctx context.Context, tx pgx.Tx, ref shop.Ref, category builder.Category, title, titleEn, brand string) (int64, error) {
	var id int64
	var current builder.Category
	err := tx.QueryRow(ctx, `SELECT o.part_id,p.category FROM offers o JOIN parts p ON p.id=o.part_id
		WHERE o.shop=$1 AND o.listing_id=$2 FOR UPDATE OF o`, ref.Shop, ref.ID).Scan(&id, &current)
	known := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	if known && current == category {
		return id, nil
	}
	var created int64
	if err := tx.QueryRow(ctx, `INSERT INTO parts(category,title,title_en,brand) VALUES($1,$2,$3,$4) RETURNING id`,
		category, title, titleEn, brand).Scan(&created); err != nil {
		return 0, err
	}
	if known {
		if _, err := tx.Exec(ctx, `UPDATE offers SET part_id=$3 WHERE shop=$1 AND listing_id=$2`, ref.Shop, ref.ID, created); err != nil {
			return 0, err
		}
		_, err = tx.Exec(ctx, `DELETE FROM parts WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM offers WHERE part_id=$1)`, id)
		return created, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO offers(shop,listing_id,part_id,title,url,in_stock,checked_at)
		VALUES($1,$2,$3,$4,'',false,now()) ON CONFLICT DO NOTHING`, ref.Shop, ref.ID, created, title)
	return created, err
}

// SaveSpecRead saves a read on the listing's part, merging partial reads and
// retaining fields another request already stored. A successful reread
// replaces old-version or mismatched data.
func (s *Store) SaveSpecRead(ctx context.Context, read specread.Cached) error {
	if read.AIFields == nil {
		read.AIFields = []string{}
	}
	if read.FieldSources == nil {
		read.FieldSources = map[string]string{}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockParts(ctx, tx); err != nil {
		return err
	}
	id, err := partFor(ctx, tx, read.Ref, read.Category, read.Title, read.TitleEn, "")
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		WITH e AS (SELECT $2::jsonb AS specs,$3::text[] AS ai_fields,$4::boolean AS matches_category,$5::text AS model,
			$6::int AS parser_version,$7::timestamptz AS read_at,$8::text AS title,$9::text AS title_en,
			$10::jsonb AS field_sources,$11::text AS source_url,$12::timestamptz AS web_miss_at,$13::text AS web_miss_key,
			$14::timestamptz AS table_read_at)
		UPDATE parts p SET
			specs=CASE WHEN e.matches_category AND p.matches_category AND p.parser_version>=4
				THEN p.specs || e.specs ELSE e.specs END,
			ai_fields=CASE WHEN e.matches_category AND p.matches_category AND p.parser_version>=4
				THEN ARRAY(SELECT f FROM unnest(p.ai_fields) AS a(f)
					WHERE NOT (e.specs ? f) AND NOT (f=ANY(e.ai_fields))) || e.ai_fields
				ELSE e.ai_fields END,
			field_sources=CASE WHEN e.matches_category AND p.matches_category AND p.parser_version>=4
				THEN p.field_sources || e.field_sources ELSE e.field_sources END,
			source_url=CASE WHEN NOT e.matches_category THEN ''
				ELSE coalesce(nullif(e.source_url,''),p.source_url) END,
			matches_category=e.matches_category, model=e.model,
			parser_version=e.parser_version, read_at=greatest(p.read_at,e.read_at),
			title=coalesce(nullif(e.title,''),p.title), title_en=coalesce(nullif(e.title_en,''),p.title_en),
			seen_at=greatest(p.seen_at,e.read_at),
			web_miss_key=CASE WHEN e.web_miss_at IS NOT NULL AND (p.web_miss_at IS NULL OR e.web_miss_at>=p.web_miss_at)
				THEN e.web_miss_key ELSE p.web_miss_key END,
			web_miss_at=greatest(p.web_miss_at,e.web_miss_at),
			table_read_at=greatest(p.table_read_at,e.table_read_at)
		FROM e WHERE p.id=$1
	`, id, read.Specs, read.AIFields, read.MatchesCategory, read.Model, read.ParserVersion,
		read.ReadAt, read.Title, read.TitleEn, read.FieldSources, read.SourceURL, read.WebMissAt, read.WebMissKey, read.TableReadAt)
	if err != nil {
		return err
	}
	if err := matchPart(ctx, tx, id, read.MakerModel); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ObserveProducts stores what live search results show: each listing's offer
// (price, stock, link) and, for a listing seen the first time, a part of its
// own, joined to the part with the same model key when there is one. Specs
// are never touched here. Each listing is stored on its own, so one that
// fails does not take the others with it.
func (s *Store) ObserveProducts(ctx context.Context, category builder.Category, brand string, listings []shop.Listing) error {
	settled := map[shop.Ref]bool{}
	if brand == "" {
		var err error
		if settled, err = s.settledListings(ctx, category, listings); err != nil {
			return err
		}
	}
	var known []shop.Listing
	var failed error
	seen := map[shop.Ref]bool{}
	for _, l := range listings {
		switch {
		case l.Ref.IsZero() || seen[l.Ref]:
		case settled[l.Ref]:
			known = append(known, l)
		default:
			if err := s.observe(ctx, category, brand, l); err != nil {
				failed = errors.Join(failed, err)
			}
		}
		seen[l.Ref] = true
	}
	return errors.Join(failed, s.RefreshKnownProducts(ctx, known))
}

// settledListings are those whose part is in the category and has its model
// key: a search only renews their price, title and stock.
func (s *Store) settledListings(ctx context.Context, category builder.Category, listings []shop.Listing) (map[shop.Ref]bool, error) {
	out := map[shop.Ref]bool{}
	if len(listings) == 0 {
		return out, nil
	}
	shops, ids := make([]string, len(listings)), make([]string, len(listings))
	for i, l := range listings {
		shops[i], ids[i] = l.Ref.Shop, l.Ref.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT o.shop, o.listing_id FROM offers o JOIN parts p ON p.id=o.part_id
		JOIN unnest($1::text[], $2::text[]) AS r(shop, id) ON o.shop=r.shop AND o.listing_id=r.id
		WHERE p.category=$3 AND p.model_key IS NOT NULL`, shops, ids, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref shop.Ref
		if err := rows.Scan(&ref.Shop, &ref.ID); err != nil {
			return nil, err
		}
		out[ref] = true
	}
	return out, rows.Err()
}

func (s *Store) observe(ctx context.Context, category builder.Category, brand string, l shop.Listing) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockParts(ctx, tx); err != nil {
		return err
	}
	id, err := partFor(ctx, tx, l.Ref, category, l.Title, l.TitleEn, brand)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE parts SET title=coalesce(nullif($2,''),title), title_en=coalesce(nullif($3,''),title_en),
			brand=coalesce(nullif($4,''),brand), seen_at=now() WHERE id=$1
	`, id, l.Title, l.TitleEn, brand); err != nil {
		return err
	}
	if err := upsertOffer(ctx, tx, id, l); err != nil {
		return err
	}
	if err := matchPart(ctx, tx, id, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// partsLock is taken first by every transaction that writes parts and offers.
// Searches, the background sweep and spec reads touch the same rows, each in
// its own order; without one lock they deadlock and PostgreSQL drops the
// results of one. The transactions are short, so they simply take turns.
const partsLock = 781580775

func lockParts(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, partsLock)
	return err
}

func upsertOffer(ctx context.Context, tx pgx.Tx, partID int64, l shop.Listing) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO offers(shop,listing_id,part_id,title,url,image,price_tomans,in_stock,fetched_at,checked_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,now(),now())
		ON CONFLICT (shop,listing_id) DO UPDATE SET
			title=EXCLUDED.title, url=EXCLUDED.url, image=EXCLUDED.image, price_tomans=EXCLUDED.price_tomans,
			in_stock=EXCLUDED.in_stock, fetched_at=EXCLUDED.fetched_at, checked_at=EXCLUDED.checked_at
	`, l.Ref.Shop, l.Ref.ID, partID, l.Title, l.URL, l.Image, l.PriceTomans, l.InStock && l.PriceTomans != nil)
	return err
}

// RefreshKnownProducts updates the stored offers of listings that are already
// known, from live quotes or uncategorized searches. Only a categorized
// observation can introduce a part.
func (s *Store) RefreshKnownProducts(ctx context.Context, listings []shop.Listing) error {
	if len(listings) == 0 {
		return nil
	}
	batch := &pgx.Batch{} // one transaction, so the lock covers all of it
	batch.Queue(`SELECT pg_advisory_xact_lock($1)`, partsLock)
	for _, l := range listings {
		if l.Ref.IsZero() {
			continue
		}
		batch.Queue(`
			UPDATE offers SET title=coalesce(nullif($3,''),title), url=coalesce(nullif($4,''),url),
				image=coalesce(nullif($5,''),image), price_tomans=$6, in_stock=$7, fetched_at=now(), checked_at=now()
			WHERE shop=$1 AND listing_id=$2
		`, l.Ref.Shop, l.Ref.ID, l.Title, l.URL, l.Image, l.PriceTomans, l.InStock && l.PriceTomans != nil)
		batch.Queue(`
			UPDATE parts SET title=coalesce(nullif($3,''),title), title_en=coalesce(nullif($4,''),title_en), seen_at=now()
			WHERE id=(SELECT part_id FROM offers WHERE shop=$1 AND listing_id=$2)
		`, l.Ref.Shop, l.Ref.ID, l.Title, l.TitleEn)
	}
	return s.pool.SendBatch(ctx, batch).Close()
}

// PartIDs maps each listing to the part holding its offer, for those known.
func (s *Store) PartIDs(ctx context.Context, refs []shop.Ref) (map[shop.Ref]int64, error) {
	out := make(map[shop.Ref]int64, len(refs))
	for _, ref := range refs {
		var id int64
		err := s.pool.QueryRow(ctx, `SELECT part_id FROM offers WHERE shop=$1 AND listing_id=$2`, ref.Shop, ref.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[ref] = id
	}
	return out, nil
}

// CheapestOther returns the cheapest in-stock stored offer of the part other
// than ref, or ok=false when there is none.
func (s *Store) CheapestOther(ctx context.Context, partID int64, ref shop.Ref) (shop.Ref, int64, bool, error) {
	var other shop.Ref
	var price int64
	err := s.pool.QueryRow(ctx, `SELECT shop, listing_id, price_tomans FROM offers
		WHERE part_id=$1 AND in_stock AND price_tomans IS NOT NULL AND NOT (shop=$2 AND listing_id=$3)
		ORDER BY price_tomans, shop, listing_id LIMIT 1`, partID, ref.Shop, ref.ID).Scan(&other.Shop, &other.ID, &price)
	if errors.Is(err, pgx.ErrNoRows) {
		return shop.Ref{}, 0, false, nil
	}
	if err != nil {
		return shop.Ref{}, 0, false, err
	}
	return other, price, true, nil
}

// ChipPower returns the stored board power for a graphics chip.
func (s *Store) ChipPower(ctx context.Context, chip string) (int, string, bool, error) {
	var watts int
	var source string
	err := s.pool.QueryRow(ctx, `SELECT power_watts, source_url FROM gpu_chip_power WHERE chip = $1`, chip).Scan(&watts, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", false, nil
	}
	if err != nil {
		return 0, "", false, err
	}
	return watts, source, true, nil
}

// SaveChipPower stores a graphics chip's board power.
func (s *Store) SaveChipPower(ctx context.Context, chip string, watts int, source string) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO gpu_chip_power (chip, power_watts, source_url) VALUES ($1, $2, $3)
		ON CONFLICT (chip) DO UPDATE SET power_watts = EXCLUDED.power_watts, source_url = EXCLUDED.source_url, updated_at = now()`,
		chip, watts, source)
	return err
}

// PartSummaries describes the stored parts with the given ids.
func (s *Store) PartSummaries(ctx context.Context, ids []int64) (map[int64]builder.PartSummary, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,category,title,title_en,specs FROM parts WHERE id=ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]builder.PartSummary, len(ids))
	for rows.Next() {
		var id int64
		var p builder.PartSummary
		if err := rows.Scan(&id, &p.Category, &p.Title, &p.TitleEn, &p.Specs); err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, rows.Err()
}

// PartsToRead returns up to limit parts whose specs were not read in the
// background for every, longest ago first, with the cheapest listing of each
// shop. A part is returned again after lease unless PartRead reports it.
func (s *Store) PartsToRead(ctx context.Context, every, lease time.Duration, limit int) ([]specread.StoredPart, error) {
	rows, err := s.pool.Query(ctx, `
		WITH due AS (
			SELECT id FROM parts p
			WHERE matches_category AND (specs_checked_at IS NULL OR specs_checked_at < now() - make_interval(secs => $1))
				AND EXISTS (SELECT 1 FROM offers WHERE part_id=p.id)
			ORDER BY specs_checked_at NULLS FIRST, seen_at DESC LIMIT $3
		), claimed AS (
			UPDATE parts p SET specs_checked_at=now() - make_interval(secs => $1) + make_interval(secs => $2)
			FROM due WHERE p.id=due.id RETURNING p.id, p.category, p.title, p.title_en, p.maker_read_at IS NOT NULL AS asked
		)
		SELECT c.id, c.category, concat_ws(' / ', c.title, nullif(c.title_en,'')), c.asked, array_agg(o.shop ORDER BY o.shop), array_agg(o.listing_id ORDER BY o.shop)
		FROM claimed c JOIN (
			SELECT DISTINCT ON (part_id, shop) part_id, shop, listing_id FROM offers
			ORDER BY part_id, shop, in_stock DESC, price_tomans NULLS LAST, listing_id
		) o ON o.part_id=c.id
		GROUP BY c.id, c.category, c.title, c.title_en, c.asked ORDER BY c.id`, every.Seconds(), lease.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []specread.StoredPart
	for rows.Next() {
		var p specread.StoredPart
		var shops, ids []string
		if err := rows.Scan(&p.ID, &p.Category, &p.Title, &p.MakerAsked, &shops, &ids); err != nil {
			return nil, err
		}
		for i := range shops {
			p.Refs = append(p.Refs, shop.Ref{Shop: shops[i], ID: ids[i]})
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PartRead records that the part's specs were read now, and whether the
// maker's site was asked for them all.
func (s *Store) PartRead(ctx context.Context, id int64, makerAsked bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE parts SET specs_checked_at=now(),
		maker_read_at=CASE WHEN $2 THEN coalesce(maker_read_at,now()) ELSE maker_read_at END WHERE id=$1`, id, makerAsked)
	return err
}
