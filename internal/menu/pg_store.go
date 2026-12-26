package menu

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists dishes in PostgreSQL while exposing only domain types and errors.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgreSQL-backed dish store.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// ByID returns the dish with id or ErrNotFound.
func (s *PostgresStore) ByID(ctx context.Context, id string) (Dish, error) {
	var d Dish
	err := s.pool.QueryRow(ctx, `
		SELECT id, restaurant_id, name, price_santim, is_fasting, is_available, image_key, image_type, image_url
		FROM dishes
		WHERE id = $1
	`, id).Scan(&d.ID, &d.RestaurantID, &d.Name, &d.PriceSantim, &d.IsFasting, &d.IsAvailable, &d.ImageKey, &d.ImageType, &d.ImageURL)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Dish{}, ErrNotFound
		}
		return Dish{}, err
	}
	return d, nil
}

// ByIDs batch-fetches requested dishes in a single SQL query.
func (s *PostgresStore) ByIDs(ctx context.Context, ids []string) (map[string]Dish, error) {
	out := make(map[string]Dish, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, restaurant_id, name, price_santim, is_fasting, is_available, image_key, image_type, image_url
		FROM dishes
		WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var d Dish
		if err := rows.Scan(&d.ID, &d.RestaurantID, &d.Name, &d.PriceSantim, &d.IsFasting, &d.IsAvailable, &d.ImageKey, &d.ImageType, &d.ImageURL); err != nil {
			return nil, err
		}
		out[d.ID] = d
	}
	return out, rows.Err()
}

// Page returns filtered dishes and total matching count.
func (s *PostgresStore) Page(ctx context.Context, f Filter, page, limit int) ([]Dish, int, error) {
	clauses := []string{"1=1"}
	args := []any{}

	if f.RestaurantID != "" {
		args = append(args, f.RestaurantID)
		clauses = append(clauses, fmt.Sprintf("restaurant_id = $%d", len(args)))
	}
	if f.IsFasting != nil {
		args = append(args, *f.IsFasting)
		clauses = append(clauses, fmt.Sprintf("is_fasting = $%d", len(args)))
	}
	if f.Available != nil {
		args = append(args, *f.Available)
		clauses = append(clauses, fmt.Sprintf("is_available = $%d", len(args)))
	}

	where := strings.Join(clauses, " AND ")

	var total int
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM dishes WHERE %s", where)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	args = append(args, limit, offset)
	querySQL := fmt.Sprintf(`
		SELECT id, restaurant_id, name, price_santim, is_fasting, is_available, image_key, image_type, image_url
		FROM dishes
		WHERE %s
		ORDER BY id ASC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]Dish, 0)
	for rows.Next() {
		var d Dish
		if err := rows.Scan(&d.ID, &d.RestaurantID, &d.Name, &d.PriceSantim, &d.IsFasting, &d.IsAvailable, &d.ImageKey, &d.ImageType, &d.ImageURL); err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// Create inserts a new dish into PostgreSQL.
func (s *PostgresStore) Create(ctx context.Context, d Dish) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO dishes (id, restaurant_id, name, price_santim, is_fasting, is_available, image_key, image_type, image_url)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, d.ID, d.RestaurantID, d.Name, d.PriceSantim, d.IsFasting, d.IsAvailable, d.ImageKey, d.ImageType, d.ImageURL)
	return err
}

// Update modifies an existing dish row or returns ErrNotFound.
func (s *PostgresStore) Update(ctx context.Context, d Dish) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE dishes
		SET name = $2, price_santim = $3, is_fasting = $4, is_available = $5,
		    image_key = $6, image_type = $7, image_url = $8
		WHERE id = $1
	`, d.ID, d.Name, d.PriceSantim, d.IsFasting, d.IsAvailable, d.ImageKey, d.ImageType, d.ImageURL)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
