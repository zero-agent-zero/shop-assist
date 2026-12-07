package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/specread"
)

// CachedSpecRead returns the stored AI read for a product and category.
func (s *Store) CachedSpecRead(ctx context.Context, productID int64, category builder.Category) (specread.Cached, bool, error) {
	read := specread.Cached{ProductID: productID, Category: category}
	err := s.pool.QueryRow(ctx, `
		SELECT specs,ai_fields,matches_category,model,parser_version,read_at
		FROM ai_spec_reads WHERE product_id=$1 AND category=$2
	`, productID, category).Scan(&read.Specs, &read.AIFields, &read.MatchesCategory, &read.Model, &read.ParserVersion, &read.ReadAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return specread.Cached{}, false, nil
	}
	if err != nil {
		return specread.Cached{}, false, err
	}
	return read, true, nil
}

// SaveSpecRead stores a read, replacing any earlier one for the same product and category.
func (s *Store) SaveSpecRead(ctx context.Context, read specread.Cached) error {
	aiFields := read.AIFields
	if aiFields == nil {
		aiFields = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ai_spec_reads(product_id,category,specs,ai_fields,matches_category,model,parser_version,read_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (product_id,category) DO UPDATE SET specs=EXCLUDED.specs,ai_fields=EXCLUDED.ai_fields,
			matches_category=EXCLUDED.matches_category,model=EXCLUDED.model,
			parser_version=EXCLUDED.parser_version,read_at=EXCLUDED.read_at
	`, read.ProductID, read.Category, read.Specs, aiFields, read.MatchesCategory, read.Model, read.ParserVersion, read.ReadAt)
	return err
}
