package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"shop-assist/internal/catalog"
)

//go:embed migrations/*.sql
var migrations embed.FS

type Store struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, databaseURL string) (*Store, error) {
	config, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid database configuration")
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("could not initialize database pool")
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ready(ctx context.Context) error {
	var table *string
	err := s.pool.QueryRow(ctx, "SELECT to_regclass('schema_migrations')::text").Scan(&table)
	if err != nil {
		return err
	}
	if table == nil {
		return fmt.Errorf("database migrations are required")
	}
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	var version string
	err = s.pool.QueryRow(ctx, "SELECT version FROM schema_migrations ORDER BY version DESC LIMIT 1").Scan(&version)
	if err != nil || version != entries[len(entries)-1].Name() {
		return fmt.Errorf("database migration version does not match the application")
	}
	return nil
}

func (s *Store) Migrate(ctx context.Context) error {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(781580774)"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY)"); err != nil {
		return err
	}
	for _, entry := range entries {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version=$1)", entry.Name()).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		sql, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations(version) VALUES($1)", entry.Name()); err != nil {
			return err
		}
	}
	if err := seed(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) Seed(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(781580774)"); err != nil {
		return err
	}
	if err := seed(ctx, tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func seed(ctx context.Context, tx pgx.Tx) error {
	parts, err := catalog.Load()
	if err != nil {
		return err
	}
	for _, part := range parts {
		if _, err := tx.Exec(ctx, `
			INSERT INTO catalog_parts (id,category,manufacturer,model,source_url,specs)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (id) DO UPDATE SET manufacturer=excluded.manufacturer,
				model=excluded.model, source_url=excluded.source_url, specs=excluded.specs
			WHERE catalog_parts.category=excluded.category AND catalog_parts.origin='seed'
		`, part.ID, part.Category, part.Manufacturer, part.Model, part.SourceURL, part.Specs); err != nil {
			return fmt.Errorf("catalog seed %s: %w", part.ID, err)
		}
	}
	return nil
}
