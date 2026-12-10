package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/specread"
)

var (
	ErrNotLearned = errors.New("not a learned catalog part")
	ErrPartInUse  = errors.New("catalog part is used by saved builds")
)

const catalogColumns = `id,category,manufacturer,model,source_url,specs,origin,coalesce(digikala_product_id,0),learned_at`

// Catalog lists observed Digikala parts. When a product has records in more
// than one category, prefer a verified classification.
func (s *Store) Catalog(ctx context.Context) ([]catalog.Part, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT 'dk-'||product_id, category, brand, coalesce(nullif(title,''), title_en), title_en, source_url, specs,
		    CASE WHEN verified_at IS NULL THEN 'digikala' ELSE 'learned' END, product_id, verified_at, ai_fields, field_sources
		FROM (
		    SELECT DISTINCT ON (product_id) * FROM digikala_parts
		    WHERE matches_category AND coalesce(nullif(title,''), nullif(title_en,'')) IS NOT NULL
		    ORDER BY product_id, (verified_at IS NOT NULL) DESC, seen_at DESC, category
		) parts
		ORDER BY seen_at DESC, product_id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]catalog.Part, 0)
	for rows.Next() {
		var part catalog.Part
		if err := rows.Scan(&part.ID, &part.Category, &part.Manufacturer, &part.Model, &part.ModelEn, &part.SourceURL,
			&part.Specs, &part.Origin, &part.DigikalaProductID, &part.LearnedAt, &part.AIFields, &part.FieldSources); err != nil {
			return nil, err
		}
		result = append(result, part)
	}
	return result, rows.Err()
}

// LegacyCatalogParts resolves persisted catalog IDs, including retired parts.
// These records remain addressable for old and shared builds.
func (s *Store) LegacyCatalogParts(ctx context.Context, ids []string) ([]catalog.Part, error) {
	return s.queryLegacyCatalog(ctx, "WHERE id=ANY($1)", ids)
}

func (s *Store) queryLegacyCatalog(ctx context.Context, where string, args ...any) ([]catalog.Part, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+catalogColumns+" FROM catalog_parts "+where+" ORDER BY category,manufacturer,model,id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]catalog.Part, 0)
	for rows.Next() {
		var part catalog.Part
		if err := rows.Scan(&part.ID, &part.Category, &part.Manufacturer, &part.Model, &part.SourceURL, &part.Specs,
			&part.Origin, &part.DigikalaProductID, &part.LearnedAt); err != nil {
			return nil, err
		}
		result = append(result, part)
	}
	return result, rows.Err()
}

// LearnedParts lists only the parts confirmed by background verification.
func (s *Store) LearnedParts(ctx context.Context) ([]catalog.Part, error) {
	return s.queryLegacyCatalog(ctx, "WHERE origin='learned'")
}

func isViolation(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}

// MatchCatalogPart records the Digikala product for a part. It returns false
// when the part already has a match or the product belongs to another part.
func (s *Store) MatchCatalogPart(ctx context.Context, partID string, productID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		"UPDATE catalog_parts SET digikala_product_id=$2 WHERE id=$1 AND digikala_product_id IS NULL", partID, productID)
	if isViolation(err, "23505") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// ClearCatalogMatch forgets a part's Digikala match; false when it had none.
func (s *Store) ClearCatalogMatch(ctx context.Context, partID string) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		"UPDATE catalog_parts SET digikala_product_id=NULL WHERE id=$1 AND digikala_product_id IS NOT NULL", partID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// LearnPart saves a verified identity and makes its specs available to later
// reads in the same transaction. Retired catalog rows keep their identities.
func (s *Store) LearnPart(ctx context.Context, part catalog.Part, at time.Time) (bool, error) {
	if part.DigikalaProductID <= 0 || part.ID != fmt.Sprintf("dk-%d", part.DigikalaProductID) {
		return false, errors.New("learned part id must be dk-<productId>")
	}
	if part.Origin != catalog.OriginLearned {
		return false, errors.New("learned part origin must be learned")
	}
	if u, err := url.Parse(part.SourceURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false, errors.New("learned part needs an http or https source")
	}
	if strings.TrimSpace(part.Manufacturer) == "" || strings.TrimSpace(part.Model) == "" {
		return false, errors.New("learned part needs a manufacturer and model")
	}
	if err := builder.ValidateSpecs(part.Category, part.Specs); err != nil {
		return false, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO catalog_parts(id,category,manufacturer,model,source_url,specs,origin,digikala_product_id,learned_at)
		VALUES($1,$2,$3,$4,$5,$6,'learned',$7,$8)
		ON CONFLICT DO NOTHING
	`, part.ID, part.Category, part.Manufacturer, part.Model, part.SourceURL, part.Specs, part.DigikalaProductID, at)
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE catalog_parts SET category=$2,manufacturer=$3,model=$4,source_url=$5,specs=$6,learned_at=$8
		WHERE id=$1 AND digikala_product_id=$7 AND origin='learned' AND learned_at <= $8
	`, part.ID, part.Category, part.Manufacturer, part.Model, part.SourceURL, part.Specs, part.DigikalaProductID, at)
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `
		WITH verified AS (
		    SELECT $3::jsonb AS specs
		)
		INSERT INTO digikala_parts(
		    product_id,category,specs,ai_fields,matches_category,model,parser_version,read_at,
		    title,brand,field_sources,source_url,first_seen_at,seen_at,verified_at
		)
		SELECT $1,$2,specs,ARRAY(SELECT key FROM jsonb_object_keys(specs) AS key WHERE key <> 'integratedGraphics'),true,'verified',$4,$5,$6,$7,
		    coalesce((SELECT jsonb_object_agg(k, 'web'::text) FROM jsonb_object_keys(specs) AS k),'{}'::jsonb),$8,$5,$5,$5
		FROM verified
		ON CONFLICT (product_id,category) DO UPDATE SET
		    specs = digikala_parts.specs || excluded.specs ||
		        coalesce((SELECT jsonb_object_agg(key,value) FROM jsonb_each(digikala_parts.specs)
		            WHERE digikala_parts.field_sources->>key='user'),'{}'::jsonb),
		    ai_fields = ARRAY(SELECT DISTINCT k FROM unnest(digikala_parts.ai_fields || excluded.ai_fields) AS k
		        WHERE digikala_parts.field_sources->>k IS DISTINCT FROM 'user' AND
		            (k=ANY(digikala_parts.ai_fields) OR digikala_parts.specs->k IS DISTINCT FROM excluded.specs->k)),
		    field_sources = digikala_parts.field_sources || coalesce((
		        SELECT jsonb_object_agg(key,value) FROM jsonb_each(excluded.field_sources)
		        WHERE digikala_parts.field_sources->>key IS DISTINCT FROM 'user'
		            AND (NOT (digikala_parts.field_sources ? key) OR
		                digikala_parts.specs->key IS DISTINCT FROM excluded.specs->key)
		    ),'{}'::jsonb),
		    matches_category = true,
		    brand = coalesce(nullif(digikala_parts.brand,''),excluded.brand),
		    title = coalesce(nullif(digikala_parts.title,''),excluded.title),
		    source_url = CASE WHEN digikala_parts.source_url='' OR EXISTS (
		        SELECT 1 FROM jsonb_each(excluded.specs) WHERE digikala_parts.specs->key IS DISTINCT FROM value
		    ) THEN excluded.source_url ELSE digikala_parts.source_url END,
		    parser_version = greatest(digikala_parts.parser_version, excluded.parser_version),
		    read_at = greatest(digikala_parts.read_at, excluded.read_at),
		    verified_at = excluded.verified_at
		WHERE digikala_parts.verified_at IS NULL OR digikala_parts.verified_at <= excluded.verified_at
	`, part.DigikalaProductID, part.Category, part.Specs, specread.ParserVersion, at, part.Manufacturer+" "+part.Model, part.Manufacturer, part.SourceURL)
	if err != nil {
		return false, err
	}
	if err = tx.Commit(ctx); err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RemoveLearnedPart withdraws a verification that no saved build uses.
func (s *Store) RemoveLearnedPart(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var productID int64
	var category builder.Category
	var sourceURL string
	err = tx.QueryRow(ctx, `DELETE FROM catalog_parts WHERE id=$1 AND origin='learned'
	    RETURNING digikala_product_id,category,source_url`, id).Scan(&productID, &category, &sourceURL)
	if isViolation(err, "23503") {
		return ErrPartInUse
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotLearned
	}
	if err != nil {
		return err
	}
	// Keep the observed Digikala product and specs read from other sources.
	_, err = tx.Exec(ctx, `
		UPDATE digikala_parts SET
		    specs = CASE WHEN source_url=$3 THEN specs - ARRAY(
		        SELECT key FROM jsonb_each_text(field_sources) WHERE value='web') ELSE specs END,
		    ai_fields = CASE WHEN source_url=$3 THEN ARRAY(
		        SELECT key FROM unnest(ai_fields) AS key
		        WHERE field_sources->>key IS DISTINCT FROM 'web') ELSE ai_fields END,
		    field_sources = CASE WHEN source_url=$3 THEN field_sources - ARRAY(
		        SELECT key FROM jsonb_each_text(field_sources) WHERE value='web') ELSE field_sources END,
		    source_url = CASE WHEN source_url=$3 THEN '' ELSE source_url END,
		    verified_at = NULL
		WHERE product_id=$1 AND category=$2
	`, productID, category, sourceURL)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
