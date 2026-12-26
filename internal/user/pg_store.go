package user

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists users in PostgreSQL while exposing only domain types and errors.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgreSQL-backed user store.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// ByID returns the user matching id or ErrNotFound.
func (s *PostgresStore) ByID(ctx context.Context, id string) (User, error) {
	var u User
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT id, phone, name, role, password_hash
		FROM users
		WHERE id = $1
	`, id).Scan(&u.ID, &u.Phone, &u.Name, &role, &u.PasswordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.Role = Role(role)
	return u, nil
}

// ByPhone returns the user matching normalized phone or ErrNotFound.
func (s *PostgresStore) ByPhone(ctx context.Context, phone string) (User, error) {
	var u User
	var role string
	err := s.pool.QueryRow(ctx, `
		SELECT id, phone, name, role, password_hash
		FROM users
		WHERE phone = $1
	`, phone).Scan(&u.ID, &u.Phone, &u.Name, &role, &u.PasswordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}
	u.Role = Role(role)
	return u, nil
}

// Create inserts a new user row.
func (s *PostgresStore) Create(ctx context.Context, u User) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO users (id, phone, name, role, password_hash)
		VALUES ($1, $2, $3, $4, $5)
	`, u.ID, u.Phone, u.Name, string(u.Role), u.PasswordHash)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrDuplicatePhone
		}
		return err
	}
	return nil
}
