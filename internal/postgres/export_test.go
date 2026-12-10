package postgres

import "context"

// ExecForTest runs a raw statement so tests can write rows the way older
// code or a hostile client would.
func (s *Store) ExecForTest(ctx context.Context, sql string, args ...any) error {
	_, err := s.pool.Exec(ctx, sql, args...)
	return err
}
