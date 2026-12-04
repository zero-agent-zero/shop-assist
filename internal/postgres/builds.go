package postgres

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

var ErrBuildNotFound = errors.New("build not found")

func (s *Store) Catalog(ctx context.Context) ([]catalog.Part, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id,category,manufacturer,model,source_url,specs
		FROM catalog_parts ORDER BY category,manufacturer,model,id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]catalog.Part, 0)
	for rows.Next() {
		var part catalog.Part
		if err := rows.Scan(&part.ID, &part.Category, &part.Manufacturer, &part.Model, &part.SourceURL, &part.Specs); err != nil {
			return nil, err
		}
		result = append(result, part)
	}
	return result, rows.Err()
}

func (s *Store) ListBuilds(ctx context.Context, owner int64) ([]builder.Summary, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT b.id,b.name,b.updated_at,coalesce(sum(s.price_tomans),0)::bigint,
		       count(s.category) FILTER (WHERE s.price_tomans IS NULL)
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
		if err := rows.Scan(&build.ID, &build.Name, &build.UpdatedAt, &build.TotalTomans, &build.MissingPrices); err != nil {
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
	var build builder.Build
	err := db.QueryRow(ctx, `
		SELECT b.id,b.name,b.updated_at,
		       coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
		           'category',s.category,'catalogId',s.catalog_id,'customName',s.custom_name,
		           'specs',coalesce(c.specs,s.specs),'priceTomans',s.price_tomans,
		           'priceUpdatedAt',s.price_updated_at
		       )) ORDER BY s.category) FILTER (WHERE s.category IS NOT NULL),'[]'::jsonb)
		FROM builds b LEFT JOIN build_selections s ON s.build_id=b.id
		LEFT JOIN catalog_parts c ON c.id=s.catalog_id
		WHERE b.owner_id=$1 AND b.id=$2 GROUP BY b.id
	`, owner, id).Scan(&build.ID, &build.Name, &build.UpdatedAt, &build.Selections)
	if errors.Is(err, pgx.ErrNoRows) {
		return build, ErrBuildNotFound
	}
	if err != nil {
		return build, err
	}
	build.TotalTomans, build.MissingPrices = builder.TotalTomans(build.Selections)
	build.Checks = builder.CheckCompatibility(build.Selections)
	return build, nil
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
		_, err = tx.Exec(ctx, "INSERT INTO builds(id,owner_id,name,updated_at) VALUES($1,$2,$3,clock_timestamp())",
			id, owner, input.Name)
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
		if _, err := tx.Exec(ctx, "UPDATE builds SET name=$3, updated_at=clock_timestamp() WHERE owner_id=$1 AND id=$2", owner, id, input.Name); err != nil {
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

	byCategory := make(map[builder.Category]builder.Selection, len(previous.Selections))
	for _, selection := range previous.Selections {
		byCategory[selection.Category] = selection
	}
	for _, requested := range input.Selections {
		selection := requested.Selection
		if old, exists := byCategory[selection.Category]; exists {
			if old.CatalogID != selection.CatalogID || old.CustomName != selection.CustomName {
				if !requested.PriceEdited {
					selection.PriceTomans = nil
				}
			} else if old.PriceTomans != nil && selection.PriceTomans != nil && *old.PriceTomans == *selection.PriceTomans {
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
		if _, err := tx.Exec(ctx, `
			INSERT INTO build_selections(build_id,category,catalog_id,custom_name,specs,price_tomans,price_updated_at)
			VALUES($1,$2,nullif($3,''),nullif($4,''),$5,$6,$7)
		`, id, selection.Category, selection.CatalogID, strings.TrimSpace(selection.CustomName), customSpecs, selection.PriceTomans, selection.PriceUpdatedAt); err != nil {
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
