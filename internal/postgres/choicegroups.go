package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChoiceGroup returns a stored group of the interview's choices; found is
// false when it was never read.
func (s *Store) ChoiceGroup(ctx context.Context, name string) (raw []byte, complete bool, at time.Time, found bool, err error) {
	err = s.pool.QueryRow(ctx, `SELECT choices, complete, refreshed_at FROM choice_groups WHERE name = $1`, name).
		Scan(&raw, &complete, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, time.Time{}, false, nil
	}
	if err != nil {
		return nil, false, time.Time{}, false, err
	}
	return raw, complete, at, true, nil
}

// SaveChoiceGroup stores a group of the interview's choices, replacing the last.
func (s *Store) SaveChoiceGroup(ctx context.Context, name string, raw []byte, complete bool, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO choice_groups (name, choices, complete, refreshed_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (name) DO UPDATE SET choices = EXCLUDED.choices, complete = EXCLUDED.complete, refreshed_at = EXCLUDED.refreshed_at`,
		name, raw, complete, at)
	return err
}
