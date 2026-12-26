package complaint

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists complaints in PostgreSQL.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgreSQL-backed complaint store.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// ByID returns a complaint by ID or ErrNotFound.
func (s *PostgresStore) ByID(ctx context.Context, id string) (Complaint, error) {
	var c Complaint
	err := s.pool.QueryRow(ctx, `
		SELECT id, order_id, user_id, text, category, created_at
		FROM complaints
		WHERE id = $1
	`, id).Scan(&c.ID, &c.OrderID, &c.UserID, &c.Text, &c.Category, &c.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Complaint{}, ErrNotFound
		}
		return Complaint{}, err
	}
	return c, nil
}

// Create inserts a new complaint row.
func (s *PostgresStore) Create(ctx context.Context, c Complaint) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO complaints (id, order_id, user_id, text, category, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, c.ID, c.OrderID, c.UserID, c.Text, c.Category, c.CreatedAt)
	return err
}

// SetCategory updates the triaged category or returns ErrNotFound.
func (s *PostgresStore) SetCategory(ctx context.Context, id, category string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE complaints
		SET category = $2
		WHERE id = $1
	`, id, category)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
