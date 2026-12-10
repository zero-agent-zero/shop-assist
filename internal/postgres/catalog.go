package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

var (
	ErrNotLearned = errors.New("not a learned catalog part")
	ErrPartInUse  = errors.New("catalog part is used by saved builds")
)

const catalogColumns = `id,category,manufacturer,model,source_url,specs,origin,coalesce(digikala_product_id,0),learned_at`

func (s *Store) queryCatalog(ctx context.Context, where string) ([]catalog.Part, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+catalogColumns+" FROM catalog_parts "+where+" ORDER BY category,manufacturer,model,id")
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

func (s *Store) Catalog(ctx context.Context) ([]catalog.Part, error) {
	return s.queryCatalog(ctx, "")
}

// LearnedParts lists only the parts the app stored from Digikala products.
func (s *Store) LearnedParts(ctx context.Context) ([]catalog.Part, error) {
	return s.queryCatalog(ctx, "WHERE origin='learned'")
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

// LearnPart stores a verified part, replacing a learned row with the same id.
// It returns false when a seed row has the id or owns the Digikala product.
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
	// A learned row is replaced with what was just verified; a seed row is
	// never touched, whether it has the id or owns the product.
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO catalog_parts(id,category,manufacturer,model,source_url,specs,origin,digikala_product_id,learned_at)
		VALUES($1,$2,$3,$4,$5,$6,'learned',$7,$8)
		ON CONFLICT (id) DO UPDATE SET category=excluded.category, manufacturer=excluded.manufacturer,
			model=excluded.model, source_url=excluded.source_url, specs=excluded.specs, learned_at=excluded.learned_at
		WHERE catalog_parts.origin='learned'
	`, part.ID, part.Category, part.Manufacturer, part.Model, part.SourceURL, part.Specs, part.DigikalaProductID, at)
	if isViolation(err, "23505") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// RemoveLearnedPart deletes a learned part that no saved build uses.
func (s *Store) RemoveLearnedPart(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM catalog_parts WHERE id=$1 AND origin='learned'", id)
	if isViolation(err, "23503") {
		return ErrPartInUse
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotLearned
	}
	return nil
}
