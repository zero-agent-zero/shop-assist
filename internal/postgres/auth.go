package postgres

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"shop-assist/internal/auth"
)

func (s *Store) SaveChallenge(ctx context.Context, challenge auth.Challenge, client string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := takeLimit(ctx, tx, "request-client", client, challenge.CreatedAt, 20); err != nil {
		return err
	}
	if err := lockPhone(ctx, tx, challenge.Phone); err != nil {
		return err
	}
	var last time.Time
	err = tx.QueryRow(ctx, "SELECT created_at FROM otp_challenges WHERE phone=$1", challenge.Phone).Scan(&last)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && challenge.CreatedAt.Before(last.Add(time.Minute)) {
		return commitResult(ctx, tx, auth.ErrLimited)
	}
	if err := takeLimit(ctx, tx, "request-phone", challenge.Phone, challenge.CreatedAt, 5); err != nil {
		if errors.Is(err, auth.ErrLimited) {
			return commitResult(ctx, tx, err)
		}
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO otp_challenges(phone,digest,created_at,expires_at) VALUES($1,$2,$3,$4)
		ON CONFLICT(phone) DO UPDATE SET digest=excluded.digest, created_at=excluded.created_at,
		    expires_at=excluded.expires_at, attempts=0, consumed=false
	`, challenge.Phone, challenge.Digest, challenge.CreatedAt, challenge.ExpiresAt)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) DiscardChallenge(ctx context.Context, challenge auth.Challenge) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM otp_challenges WHERE phone=$1 AND digest=$2 AND created_at=$3", challenge.Phone, challenge.Digest, challenge.CreatedAt)
	return err
}

func (s *Store) ConsumeChallenge(ctx context.Context, phone, client string, codeDigest, sessionDigest []byte, now, sessionExpiry time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := takeLimit(ctx, tx, "verify-client", client, now, 60); err != nil {
		return err
	}
	if err := lockPhone(ctx, tx, phone); err != nil {
		return err
	}
	var digest []byte
	var expires time.Time
	var attempts int
	var consumed bool
	err = tx.QueryRow(ctx, "SELECT digest,expires_at,attempts,consumed FROM otp_challenges WHERE phone=$1", phone).Scan(&digest, &expires, &attempts, &consumed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if errors.Is(err, pgx.ErrNoRows) || !now.Before(expires) || consumed || attempts >= 5 {
		return commitResult(ctx, tx, auth.ErrInvalidCode)
	}
	if subtle.ConstantTimeCompare(digest, codeDigest) != 1 {
		if _, err := tx.Exec(ctx, "UPDATE otp_challenges SET attempts=attempts+1 WHERE phone=$1", phone); err != nil {
			return err
		}
		return commitResult(ctx, tx, auth.ErrInvalidCode)
	}
	if _, err := tx.Exec(ctx, "UPDATE otp_challenges SET consumed=true WHERE phone=$1", phone); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "INSERT INTO accounts(phone,created_at) VALUES($1,$2) ON CONFLICT(phone) DO NOTHING", phone, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO sessions(digest,account_id,expires_at) SELECT $1,id,$3 FROM accounts WHERE phone=$2
	`, sessionDigest, phone, sessionExpiry); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func lockPhone(ctx context.Context, tx pgx.Tx, phone string) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "otp:"+phone)
	return err
}

func takeLimit(ctx context.Context, tx pgx.Tx, scope, subject string, now time.Time, max int) error {
	var attempts int
	err := tx.QueryRow(ctx, `
		INSERT INTO auth_limits(scope,subject,started_at,attempts) VALUES($1,$2,$3,1)
		ON CONFLICT(scope,subject) DO UPDATE
		SET started_at = CASE WHEN auth_limits.started_at <= $4 THEN $3 ELSE auth_limits.started_at END,
		    attempts = CASE WHEN auth_limits.started_at <= $4 THEN 1 ELSE auth_limits.attempts+1 END
		WHERE auth_limits.started_at <= $4 OR auth_limits.attempts < $5
		RETURNING attempts
	`, scope, subject, now, now.Add(-time.Hour), max).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.ErrLimited
	}
	return err
}

func commitResult(ctx context.Context, tx pgx.Tx, result error) error {
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return result
}

func (s *Store) SessionAccount(ctx context.Context, digest []byte, now time.Time) (auth.Account, error) {
	var account auth.Account
	err := s.pool.QueryRow(ctx, `
		SELECT a.id,a.phone FROM sessions s JOIN accounts a ON a.id=s.account_id
		WHERE s.digest=$1 AND s.expires_at>$2
	`, digest, now).Scan(&account.ID, &account.Phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return account, auth.ErrUnauthenticated
	}
	return account, err
}

func (s *Store) DeleteSession(ctx context.Context, digest []byte) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE digest=$1", digest)
	return err
}
