package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/tsion/addis-eats-api/internal/user"
)

// PostgresRefreshStore persists hashed refresh tokens in PostgreSQL with row-locked
// rotation and replay revocation.
type PostgresRefreshStore struct {
	pool *pgxpool.Pool
}

// NewPostgresRefreshStore creates a PostgreSQL-backed RefreshStore.
func NewPostgresRefreshStore(pool *pgxpool.Pool) *PostgresRefreshStore {
	return &PostgresRefreshStore{pool: pool}
}

// Save stores a new hashed refresh token.
func (s *PostgresRefreshStore) Save(ctx context.Context, hash, userID string, role user.Role, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO refresh_tokens (hash, user_id, role, expires_at, used)
		VALUES ($1, $2, $3, $4, FALSE)
	`, hash, userID, string(role), expiresAt)
	return err
}

// Consume atomically marks a refresh token used or revokes all user sessions if reused.
func (s *PostgresRefreshStore) Consume(ctx context.Context, hash string) (string, user.Role, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var userID, role string
	var expiresAt time.Time
	var used bool

	err = tx.QueryRow(ctx, `
		SELECT user_id, role, expires_at, used
		FROM refresh_tokens
		WHERE hash = $1
		FOR UPDATE
	`, hash).Scan(&userID, &role, &expiresAt, &used)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", "", ErrInvalidToken
		}
		return "", "", err
	}

	if used {
		if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET used = TRUE WHERE user_id = $1`, userID); err != nil {
			return "", "", err
		}
		if err := tx.Commit(ctx); err != nil {
			return "", "", err
		}
		return "", "", ErrTokenReused
	}

	if time.Now().UTC().After(expiresAt) {
		return "", "", ErrInvalidToken
	}

	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET used = TRUE WHERE hash = $1`, hash); err != nil {
		return "", "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return userID, user.Role(role), nil
}
