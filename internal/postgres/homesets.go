package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/homeset"
)

// HomeSets reads the owner's home lists, oldest first.
func (s *Store) HomeSets(ctx context.Context, owner int64) ([]homeset.Set, error) {
	rows, err := s.pool.Query(ctx, `SELECT id,name,budget_tomans,items,revision,updated_at FROM home_sets
		WHERE owner_id=$1 ORDER BY created_at,id`, owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (homeset.Set, error) {
		var set homeset.Set
		err := row.Scan(&set.ID, &set.Name, &set.BudgetTomans, &set.Items, &set.Revision, &set.UpdatedAt)
		return set, err
	})
}

// SaveHomeSet replaces the owner's list, or adds it when set.Revision is 0,
// and returns its new revision. It is homeset.ErrChanged when set.Revision is
// not the stored one, and homeset.ErrTooMany when there is no room to add it.
func (s *Store) SaveHomeSet(ctx context.Context, owner int64, set homeset.Set) (int64, error) {
	if set.Items == nil {
		set.Items = []homeset.SetItem{}
	}
	var revision int64
	if set.Revision > 0 {
		err := s.pool.QueryRow(ctx, `UPDATE home_sets SET name=$3,budget_tomans=$4,items=$5,revision=revision+1,updated_at=now()
			WHERE owner_id=$1 AND id=$2 AND revision=$6 RETURNING revision`,
			owner, set.ID, set.Name, set.BudgetTomans, set.Items, set.Revision).Scan(&revision)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, homeset.ErrChanged
		}
		return revision, err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// One at a time for an account, or two could both take the last place.
		if _, err := tx.Exec(ctx, "SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE", owner); err != nil {
			return err
		}
		var count int
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT count(*),coalesce(bool_or(id=$2),false) FROM home_sets WHERE owner_id=$1", owner, set.ID).
			Scan(&count, &exists); err != nil {
			return err
		}
		switch {
		case exists:
			return homeset.ErrChanged
		case count >= homeset.MaxSets:
			return homeset.ErrTooMany
		}
		return tx.QueryRow(ctx, `INSERT INTO home_sets(owner_id,id,name,budget_tomans,items,revision) VALUES($1,$2,$3,$4,$5,1) RETURNING revision`,
			owner, set.ID, set.Name, set.BudgetTomans, set.Items).Scan(&revision)
	})
	return revision, err
}

// DeleteHomeSet deletes the owner's list; one that is not there is no error.
func (s *Store) DeleteHomeSet(ctx context.Context, owner int64, id string) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM home_sets WHERE owner_id=$1 AND id=$2", owner, id)
	return err
}
