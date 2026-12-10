package postgres

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
)

var ErrBuildNotFound = errors.New("build not found")

func (s *Store) ListBuilds(ctx context.Context, owner int64) ([]builder.Summary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.id,b.name,b.updated_at,coalesce(sum(s.price_tomans*s.quantity),0)::bigint,
		       count(s.category) FILTER (WHERE s.price_tomans IS NULL),
		       b.budget_tomans,count(DISTINCT s.category),b.share_token IS NOT NULL,
		       coalesce(sum(s.price_tomans*s.quantity) FILTER (WHERE s.price_source='manual'),0)::bigint,
		       count(s.price_tomans) FILTER (WHERE s.price_source='manual'),
		       coalesce(sum(s.price_tomans*s.quantity) FILTER (WHERE s.price_source='digikala'),0)::bigint,
		       count(s.price_tomans) FILTER (WHERE s.price_source='digikala'),
		       min(s.price_updated_at) FILTER (WHERE s.price_source='digikala' AND s.price_tomans IS NOT NULL)
		FROM builds b LEFT JOIN build_selections s ON s.build_id=b.id
		WHERE b.owner_id=$1 GROUP BY b.id ORDER BY b.updated_at DESC,b.id
	`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]builder.Summary, 0)
	for rows.Next() {
		var build builder.Summary
		if err := rows.Scan(&build.ID, &build.Name, &build.UpdatedAt, &build.TotalTomans, &build.MissingPrices,
			&build.BudgetTomans, &build.PartCount, &build.Shared,
			&build.Prices.ManualTomans, &build.Prices.ManualCount, &build.Prices.DigikalaTomans, &build.Prices.DigikalaCount,
			&build.Prices.OldestDigikalaAt); err != nil {
			return nil, err
		}
		result = append(result, build)
	}
	return result, rows.Err()
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Store) GetBuild(ctx context.Context, owner int64, id string) (builder.Build, error) {
	return readBuild(ctx, s.pool, owner, id)
}

func readBuild(ctx context.Context, db querier, owner int64, id string) (builder.Build, error) {
	return scanBuild(db.QueryRow(ctx, buildQuery+" WHERE b.owner_id=$1 AND b.id=$2 GROUP BY b.id", owner, id))
}

const buildQuery = `
	SELECT b.id,b.name,b.updated_at,b.budget_tomans,coalesce(b.share_token,''),
	       coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
	           'category',s.category,'catalogId',s.catalog_id,'customName',s.custom_name,
	           'catalogName',c.manufacturer || ' ' || c.model,
	           'specs',coalesce(c.specs,s.specs),'priceTomans',s.price_tomans,
	           'priceUpdatedAt',s.price_updated_at,'priceSource',s.price_source,'digikala',s.digikala,
	           'aiFields',s.ai_fields,'fieldSources',nullif(s.field_sources,'{}'::jsonb),
	           'sourceUrl',nullif(s.spec_source_url,''),'quantity',nullif(s.quantity,1)
	       )) ORDER BY s.category,s.position) FILTER (WHERE s.category IS NOT NULL),'[]'::jsonb)
	FROM builds b LEFT JOIN build_selections s ON s.build_id=b.id
	LEFT JOIN catalog_parts c ON c.id=s.catalog_id`

func scanBuild(row pgx.Row) (builder.Build, error) {
	var build builder.Build
	err := row.Scan(&build.ID, &build.Name, &build.UpdatedAt, &build.BudgetTomans, &build.ShareToken, &build.Selections)
	if errors.Is(err, pgx.ErrNoRows) {
		return build, ErrBuildNotFound
	}
	if err != nil {
		return build, err
	}
	for i := range build.Selections {
		// Normalize stored specs so older rows use the current spellings.
		build.Selections[i].Specs = builder.NormalizeSpecs(build.Selections[i].Specs)
	}
	review := builder.ReviewSelections(build.Selections)
	build.TotalTomans, build.MissingPrices = review.TotalTomans, review.MissingPrices
	build.Checks, build.Power, build.Prices = review.Checks, review.Power, review.Prices
	categories := make(map[builder.Category]bool, len(build.Selections))
	for _, selection := range build.Selections {
		categories[selection.Category] = true
	}
	build.PartCount = len(categories)
	build.Shared = build.ShareToken != ""
	return build, nil
}

// SharedBuild reads a build by its public share token.
func (s *Store) SharedBuild(ctx context.Context, token string) (builder.Build, error) {
	return scanBuild(s.pool.QueryRow(ctx, buildQuery+" WHERE b.share_token=$1 GROUP BY b.id", token))
}

// ShareBuild returns the build's share token, creating one when absent.
func (s *Store) ShareBuild(ctx context.Context, owner int64, id string) (string, error) {
	var random [18]byte
	rand.Read(random[:])
	var token string
	err := s.pool.QueryRow(ctx, `
		UPDATE builds SET share_token=coalesce(share_token,$3) WHERE owner_id=$1 AND id=$2 RETURNING share_token
	`, owner, id, base64.RawURLEncoding.EncodeToString(random[:])).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrBuildNotFound
	}
	return token, err
}

// UnshareBuild revokes the share link; a later share issues a new token.
func (s *Store) UnshareBuild(ctx context.Context, owner int64, id string) error {
	tag, err := s.pool.Exec(ctx, "UPDATE builds SET share_token=NULL WHERE owner_id=$1 AND id=$2", owner, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrBuildNotFound
	}
	return nil
}

func (s *Store) SaveBuild(ctx context.Context, owner int64, id string, input builder.BuildInput) (builder.Build, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return builder.Build{}, err
	}
	defer tx.Rollback(ctx)

	if id == "" {
		var random [16]byte
		rand.Read(random[:])
		id = hex.EncodeToString(random[:])
		_, err = tx.Exec(ctx, "INSERT INTO builds(id,owner_id,name,budget_tomans,updated_at) VALUES($1,$2,$3,$4,clock_timestamp())",
			id, owner, input.Name, input.BudgetTomans)
		if err != nil {
			return builder.Build{}, err
		}
	} else {
		// Acquire the owner's row lock before replacing its selections.
		var locked string
		err := tx.QueryRow(ctx, "SELECT id FROM builds WHERE owner_id=$1 AND id=$2 FOR UPDATE", owner, id).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return builder.Build{}, ErrBuildNotFound
		}
		if err != nil {
			return builder.Build{}, err
		}
		if _, err := tx.Exec(ctx, "UPDATE builds SET name=$3, budget_tomans=$4, updated_at=clock_timestamp() WHERE owner_id=$1 AND id=$2", owner, id, input.Name, input.BudgetTomans); err != nil {
			return builder.Build{}, err
		}
	}
	previous, err := readBuild(ctx, tx, owner, id)
	if err != nil {
		return builder.Build{}, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM build_selections WHERE build_id=$1", id); err != nil {
		return builder.Build{}, err
	}

	// Single categories match their previous row by category. Drives match
	// the first unused previous drive with the same identity, so reordered or
	// identical drives keep their own unedited manual prices.
	byCategory := make(map[builder.Category]builder.Selection, len(previous.Selections))
	var previousDrives []builder.Selection
	for _, selection := range previous.Selections {
		if selection.Category == builder.Storage {
			previousDrives = append(previousDrives, selection)
		} else {
			byCategory[selection.Category] = selection
		}
	}
	usedDrives := make([]bool, len(previousDrives))
	previousFor := func(selection builder.Selection) (builder.Selection, bool) {
		if selection.Category != builder.Storage {
			old, exists := byCategory[selection.Category]
			return old, exists
		}
		key := driveIdentity(selection)
		for i, old := range previousDrives {
			if !usedDrives[i] && driveIdentity(old) == key {
				usedDrives[i] = true
				return old, true
			}
		}
		return builder.Selection{}, false
	}
	drivePosition := 0
	for _, requested := range input.Selections {
		selection := requested.Selection
		position := 0
		if selection.Category == builder.Storage {
			position = drivePosition
			drivePosition++
		}
		source, snapshot := builder.PriceManual, any(nil)
		if selection.PriceSource == builder.PriceDigikala && selection.Digikala != nil {
			// The handler has already verified the quote; store it as given.
			source, snapshot = builder.PriceDigikala, selection.Digikala
			selection.PriceTomans = selection.Digikala.PriceTomans
			selection.PriceUpdatedAt = nil
			if selection.PriceTomans != nil {
				fetched := selection.Digikala.FetchedAt
				selection.PriceUpdatedAt = &fetched
			}
		} else if old, hasOld := previousFor(selection); hasOld {
			if old.CatalogID != selection.CatalogID || old.CustomName != selection.CustomName {
				if !requested.PriceEdited {
					selection.PriceTomans = nil
				}
			} else if old.PriceSource == builder.PriceManual && old.PriceTomans != nil && selection.PriceTomans != nil && *old.PriceTomans == *selection.PriceTomans {
				selection.PriceUpdatedAt = old.PriceUpdatedAt
			}
		}
		if selection.PriceTomans != nil && selection.PriceUpdatedAt == nil {
			now := time.Now().UTC()
			selection.PriceUpdatedAt = &now
		}
		customSpecs := selection.Specs
		if selection.CatalogID != "" {
			customSpecs = builder.Specs{}
		}
		var aiFields []string // NULL for catalog selections and when none are marked
		if selection.CatalogID == "" && len(selection.AIFields) > 0 {
			aiFields = selection.AIFields
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO build_selections(build_id,category,catalog_id,custom_name,specs,price_tomans,price_updated_at,price_source,digikala,ai_fields,position,quantity,field_sources,spec_source_url)
			VALUES($1,$2,nullif($3,''),nullif($4,''),$5,$6,$7,$8,$9,$10,$11,$12,coalesce($13,'{}'::jsonb),$14)
		`, id, selection.Category, selection.CatalogID, strings.TrimSpace(selection.CustomName), customSpecs, selection.PriceTomans, selection.PriceUpdatedAt, source, snapshot, aiFields, position, selection.Units(), selection.FieldSources, selection.SourceURL); err != nil {
			return builder.Build{}, err
		}
	}
	build, err := readBuild(ctx, tx, owner, id)
	if err != nil {
		return builder.Build{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return builder.Build{}, err
	}
	return build, nil
}

// driveIdentity is what makes two drive rows the same drive: catalog ID,
// else Digikala product, else the trimmed custom name.
func driveIdentity(selection builder.Selection) string {
	switch {
	case selection.CatalogID != "":
		return "c:" + selection.CatalogID
	case selection.Digikala != nil:
		return "d:" + strconv.FormatInt(selection.Digikala.ProductID, 10)
	default:
		return "n:" + strings.TrimSpace(selection.CustomName)
	}
}

func (s *Store) DeleteBuild(ctx context.Context, owner int64, id string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM builds WHERE owner_id=$1 AND id=$2", owner, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrBuildNotFound
	}
	return nil
}
