package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
)

// CachedSpecRead returns the stored specs for a product and category.
func (s *Store) CachedSpecRead(ctx context.Context, productID int64, category builder.Category) (specread.Cached, bool, error) {
	read := specread.Cached{ProductID: productID, Category: category}
	err := s.pool.QueryRow(ctx, `
		SELECT specs,ai_fields,matches_category,model,parser_version,read_at,title,title_en,field_sources,source_url,
			web_miss_at,web_miss_key,table_read_at
		FROM digikala_parts WHERE product_id=$1 AND category=$2 AND parser_version>0
	`, productID, category).Scan(&read.Specs, &read.AIFields, &read.MatchesCategory, &read.Model, &read.ParserVersion,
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

// SaveSpecRead merges partial reads, retaining fields another request already
// stored. A successful reread replaces old-version or mismatched data.
func (s *Store) SaveSpecRead(ctx context.Context, read specread.Cached) error {
	if read.AIFields == nil {
		read.AIFields = []string{}
	}
	if read.FieldSources == nil {
		read.FieldSources = map[string]string{}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO digikala_parts AS p(product_id,category,specs,ai_fields,matches_category,model,parser_version,read_at,
			title,title_en,field_sources,source_url,first_seen_at,seen_at,web_miss_at,web_miss_key,table_read_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$8,$8,$13,$14,$15)
		ON CONFLICT (product_id,category) DO UPDATE SET
			specs=CASE WHEN EXCLUDED.matches_category AND p.matches_category AND p.parser_version>=4
				THEN p.specs || EXCLUDED.specs ELSE EXCLUDED.specs END,
			ai_fields=CASE WHEN EXCLUDED.matches_category AND p.matches_category AND p.parser_version>=4
				THEN ARRAY(SELECT f FROM unnest(p.ai_fields) AS a(f)
					WHERE NOT (EXCLUDED.specs ? f) AND NOT (f=ANY(EXCLUDED.ai_fields))) || EXCLUDED.ai_fields
				ELSE EXCLUDED.ai_fields END,
			field_sources=CASE WHEN EXCLUDED.matches_category AND p.matches_category AND p.parser_version>=4
				THEN p.field_sources || EXCLUDED.field_sources ELSE EXCLUDED.field_sources END,
			source_url=CASE WHEN NOT EXCLUDED.matches_category THEN ''
				ELSE coalesce(nullif(EXCLUDED.source_url,''),p.source_url) END,
			matches_category=EXCLUDED.matches_category, model=EXCLUDED.model,
			parser_version=EXCLUDED.parser_version, read_at=greatest(p.read_at,EXCLUDED.read_at),
			title=coalesce(nullif(EXCLUDED.title,''),p.title), title_en=coalesce(nullif(EXCLUDED.title_en,''),p.title_en),
			seen_at=greatest(p.seen_at,EXCLUDED.seen_at),
			web_miss_key=CASE WHEN EXCLUDED.web_miss_at IS NOT NULL AND (p.web_miss_at IS NULL OR EXCLUDED.web_miss_at>=p.web_miss_at)
				THEN EXCLUDED.web_miss_key ELSE p.web_miss_key END,
			web_miss_at=greatest(p.web_miss_at,EXCLUDED.web_miss_at),
			table_read_at=greatest(p.table_read_at,EXCLUDED.table_read_at)
	`, read.ProductID, read.Category, read.Specs, read.AIFields, read.MatchesCategory, read.Model, read.ParserVersion,
		read.ReadAt, read.Title, read.TitleEn, read.FieldSources, read.SourceURL, read.WebMissAt, read.WebMissKey, read.TableReadAt)
	return err
}

// ObserveProducts stores identity and recency from live search results.
// Resale prices and stock are fetched live.
func (s *Store) ObserveProducts(ctx context.Context, category builder.Category, brand string, products []pricing.Product) error {
	if len(products) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, product := range products {
		if product.ID <= 0 {
			continue
		}
		batch.Queue(`
			INSERT INTO digikala_parts AS p(product_id,category,specs,matches_category,model,parser_version,read_at,title,title_en,brand)
			VALUES($1,$2,'{}',true,'',0,now(),$3,$4,$5)
			ON CONFLICT (product_id,category) DO UPDATE SET
				title=coalesce(nullif(EXCLUDED.title,''),p.title),
				title_en=coalesce(nullif(EXCLUDED.title_en,''),p.title_en),
				brand=coalesce(nullif(EXCLUDED.brand,''),p.brand), seen_at=now()
		`, product.ID, category, product.Title, product.TitleEn, brand)
	}
	return s.pool.SendBatch(ctx, batch).Close()
}

// RefreshKnownProducts updates identities from uncategorized live quotes or
// searches. Only a categorized observation can introduce a catalog row.
func (s *Store) RefreshKnownProducts(ctx context.Context, products []pricing.Product) error {
	batch := &pgx.Batch{}
	for _, product := range products {
		if product.ID > 0 {
			batch.Queue(`
				UPDATE digikala_parts SET
					title=coalesce(nullif($2,''),title),
					title_en=coalesce(nullif($3,''),title_en), seen_at=now()
				WHERE product_id=$1
			`, product.ID, product.Title, product.TitleEn)
		}
	}
	return s.pool.SendBatch(ctx, batch).Close()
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
