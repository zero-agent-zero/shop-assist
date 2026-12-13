package postgres

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/shop"
	"shop-assist/internal/specread"
)

const catalogQuery = `
	SELECT p.id, p.category, p.brand, coalesce(nullif(p.title,''), p.title_en), p.title_en, p.source_url, p.specs,
	    p.ai_fields, p.field_sources, o.shop, o.listing_id,
	    (SELECT coalesce(jsonb_agg(jsonb_build_object('shop', x.shop, 'title', x.title, 'url', x.url, 'priceTomans', x.price_tomans, 'inStock', x.in_stock)
	        ORDER BY x.in_stock AND x.price_tomans IS NOT NULL DESC, x.price_tomans, x.shop), '[]'::jsonb)
	     FROM offers x WHERE x.part_id=p.id) AS offers,
	    coalesce((SELECT x.image FROM offers x WHERE x.part_id=p.id AND x.image<>''
	        ORDER BY x.in_stock DESC, x.price_tomans NULLS LAST, x.shop LIMIT 1), '') AS image
	FROM parts p LEFT JOIN LATERAL (
	    SELECT shop, listing_id FROM offers WHERE part_id=p.id
	    ORDER BY in_stock DESC, price_tomans IS NULL, price_tomans, shop LIMIT 1
	) o ON true`

func (s *Store) queryCatalog(ctx context.Context, where string, args ...any) ([]catalog.Part, error) {
	rows, err := s.pool.Query(ctx, catalogQuery+where+" ORDER BY p.seen_at DESC, p.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]catalog.Part, 0)
	for rows.Next() {
		var part catalog.Part
		var shopCode, listingID *string
		if err := rows.Scan(&part.PartID, &part.Category, &part.Manufacturer, &part.Model, &part.ModelEn, &part.SourceURL,
			&part.Specs, &part.AIFields, &part.FieldSources, &shopCode, &listingID, &part.Offers, &part.Image); err != nil {
			return nil, err
		}
		part.ID = catalog.ID(part.PartID)
		if shopCode != nil && listingID != nil {
			part.Ref = &shop.Ref{Shop: *shopCode, ID: *listingID}
		}
		result = append(result, part)
	}
	return result, rows.Err()
}

// Catalog lists the stored parts that fit their category and have a title,
// most recently seen first.
func (s *Store) Catalog(ctx context.Context) ([]catalog.Part, error) {
	return s.queryCatalog(ctx, " WHERE p.matches_category AND coalesce(nullif(p.title,''), nullif(p.title_en,'')) IS NOT NULL")
}

// CatalogParts resolves catalog IDs ("p-<id>") of stored parts, including
// parts the catalog listing hides.
func (s *Store) CatalogParts(ctx context.Context, ids []string) ([]catalog.Part, error) {
	var partIDs []int64
	for _, id := range ids {
		if n, err := strconv.ParseInt(strings.TrimPrefix(id, "p-"), 10, 64); err == nil && strings.HasPrefix(id, "p-") && n > 0 {
			partIDs = append(partIDs, n)
		}
	}
	return s.queryCatalog(ctx, " WHERE p.id=ANY($1)", partIDs)
}

// LearnPart saves a verified identity on the part that holds part.Ref's offer,
// merging the verified specs into it. It returns false when that listing has
// no stored part in the category.
func (s *Store) LearnPart(ctx context.Context, part catalog.Part, at time.Time) (bool, error) {
	if part.Ref == nil || part.Ref.IsZero() {
		return false, fmt.Errorf("learned part needs a listing")
	}
	if u, err := url.Parse(part.SourceURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false, fmt.Errorf("learned part needs an http or https source")
	}
	if strings.TrimSpace(part.Manufacturer) == "" || strings.TrimSpace(part.Model) == "" {
		return false, fmt.Errorf("learned part needs a manufacturer and model")
	}
	if err := builder.ValidateSpecs(part.Category, part.Specs); err != nil {
		return false, err
	}
	tag, err := s.pool.Exec(ctx, `
		WITH verified AS (
		    SELECT $4::jsonb AS specs
		), e AS (
		    SELECT specs,
		        ARRAY(SELECT key FROM jsonb_object_keys(specs) AS key WHERE key <> 'integratedGraphics') AS ai_fields,
		        coalesce((SELECT jsonb_object_agg(k, 'web'::text) FROM jsonb_object_keys(specs) AS k),'{}'::jsonb) AS field_sources
		    FROM verified
		)
		UPDATE parts p SET
		    specs = p.specs || e.specs ||
		        coalesce((SELECT jsonb_object_agg(key,value) FROM jsonb_each(p.specs)
		            WHERE p.field_sources->>key='user'),'{}'::jsonb),
		    ai_fields = ARRAY(SELECT DISTINCT k FROM unnest(p.ai_fields || e.ai_fields) AS k
		        WHERE p.field_sources->>k IS DISTINCT FROM 'user' AND
		            (k=ANY(p.ai_fields) OR p.specs->k IS DISTINCT FROM e.specs->k)),
		    field_sources = p.field_sources || coalesce((
		        SELECT jsonb_object_agg(key,value) FROM jsonb_each(e.field_sources)
		        WHERE p.field_sources->>key IS DISTINCT FROM 'user'
		            AND (NOT (p.field_sources ? key) OR p.specs->key IS DISTINCT FROM e.specs->key)
		    ),'{}'::jsonb),
		    matches_category = true,
		    brand = coalesce(nullif(p.brand,''),$7),
		    title = coalesce(nullif(p.title,''),$8),
		    source_url = CASE WHEN p.source_url='' OR EXISTS (
		        SELECT 1 FROM jsonb_each(e.specs) WHERE p.specs->key IS DISTINCT FROM value
		    ) THEN $6 ELSE p.source_url END,
		    parser_version = greatest(p.parser_version, $5),
		    read_at = greatest(p.read_at, $9),
		    verified_at = $9
		FROM e, offers o
		WHERE o.part_id=p.id AND o.shop=$1 AND o.listing_id=$2 AND p.category=$3
		    AND (p.verified_at IS NULL OR p.verified_at <= $9)
	`, part.Ref.Shop, part.Ref.ID, part.Category, part.Specs, specread.ParserVersion, part.SourceURL,
		part.Manufacturer, part.Manufacturer+" "+part.Model, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
