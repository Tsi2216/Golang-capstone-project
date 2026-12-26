package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresStore persists orders, line items, and transactional outbox events in one ACID unit.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore creates a PostgreSQL-backed order store.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

// ByID fetches a single order and its frozen line items, returning ErrNotFound if absent.
func (s *PostgresStore) ByID(ctx context.Context, id string) (Order, error) {
	var o Order
	var status string
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, courier_id, restaurant_id, area, status,
		       subtotal_santim, delivery_santim, service_santim, total_santim,
		       created_at, updated_at
		FROM orders
		WHERE id = $1
	`, id).Scan(
		&o.ID, &o.UserID, &o.CourierID, &o.RestaurantID, &o.Area, &status,
		&o.SubtotalSantim, &o.DeliverySantim, &o.ServiceSantim, &o.TotalSantim,
		&o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}
	o.Status = Status(status)

	items, err := s.itemsForOrders(ctx, []string{o.ID})
	if err != nil {
		return Order{}, err
	}
	o.Items = items[o.ID]
	if o.Items == nil {
		o.Items = []OrderItem{}
	}
	return o, nil
}

// Page fetches scoped orders and batch-loads their line items in one extra query (no N+1).
func (s *PostgresStore) Page(ctx context.Context, f Filter, page, limit int) ([]Order, int, error) {
	clauses := []string{"1=1"}
	args := []any{}

	if f.UserID != "" {
		args = append(args, f.UserID)
		clauses = append(clauses, fmt.Sprintf("user_id = $%d", len(args)))
	}
	if f.CourierID != "" {
		args = append(args, f.CourierID)
		clauses = append(clauses, fmt.Sprintf("courier_id = $%d", len(args)))
	}
	if f.RestaurantID != "" {
		args = append(args, f.RestaurantID)
		clauses = append(clauses, fmt.Sprintf("restaurant_id = $%d", len(args)))
	}
	if f.Status != nil {
		args = append(args, string(*f.Status))
		clauses = append(clauses, fmt.Sprintf("status = $%d", len(args)))
	}

	where := strings.Join(clauses, " AND ")

	var total int
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM orders WHERE %s", where)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	args = append(args, limit, offset)
	querySQL := fmt.Sprintf(`
		SELECT id, user_id, courier_id, restaurant_id, area, status,
		       subtotal_santim, delivery_santim, service_santim, total_santim,
		       created_at, updated_at
		FROM orders
		WHERE %s
		ORDER BY created_at DESC, id ASC
		LIMIT $%d OFFSET $%d
	`, where, len(args)-1, len(args))

	rows, err := s.pool.Query(ctx, querySQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	orders := make([]Order, 0)
	orderIDs := make([]string, 0)
	for rows.Next() {
		var o Order
		var status string
		if err := rows.Scan(
			&o.ID, &o.UserID, &o.CourierID, &o.RestaurantID, &o.Area, &status,
			&o.SubtotalSantim, &o.DeliverySantim, &o.ServiceSantim, &o.TotalSantim,
			&o.CreatedAt, &o.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		o.Status = Status(status)
		o.Items = []OrderItem{}
		orders = append(orders, o)
		orderIDs = append(orderIDs, o.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	if len(orderIDs) > 0 {
		itemsByOrder, err := s.itemsForOrders(ctx, orderIDs)
		if err != nil {
			return nil, 0, err
		}
		for i := range orders {
			if its, ok := itemsByOrder[orders[i].ID]; ok {
				orders[i].Items = its
			}
		}
	}

	return orders, total, nil
}

func (s *PostgresStore) itemsForOrders(ctx context.Context, orderIDs []string) (map[string][]OrderItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT order_id, dish_id, dish_name, quantity, unit_santim
		FROM order_items
		WHERE order_id = ANY($1)
		ORDER BY dish_id ASC
	`, orderIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string][]OrderItem, len(orderIDs))
	for rows.Next() {
		var it OrderItem
		if err := rows.Scan(&it.OrderID, &it.DishID, &it.DishName, &it.Quantity, &it.UnitSantim); err != nil {
			return nil, err
		}
		out[it.OrderID] = append(out[it.OrderID], it)
	}
	return out, rows.Err()
}

// Create inserts the order, all order_items, and the order.created outbox row inside
// a single PostgreSQL transaction. Any CHECK constraint violation rolls back everything.
func (s *PostgresStore) Create(ctx context.Context, o Order) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		INSERT INTO orders (
			id, user_id, courier_id, restaurant_id, area, status,
			subtotal_santim, delivery_santim, service_santim, total_santim,
			created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, o.ID, o.UserID, o.CourierID, o.RestaurantID, o.Area, string(o.Status),
		o.SubtotalSantim, o.DeliverySantim, o.ServiceSantim, o.TotalSantim,
		o.CreatedAt, o.UpdatedAt)
	if err != nil {
		return err
	}

	for _, it := range o.Items {
		orderID := it.OrderID
		if orderID == "" {
			orderID = o.ID
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO order_items (order_id, dish_id, dish_name, quantity, unit_santim)
			VALUES ($1, $2, $3, $4, $5)
		`, orderID, it.DishID, it.DishName, it.Quantity, it.UnitSantim)
		if err != nil {
			return err
		}
	}

	eventID := newID("ev")
	payload, err := json.Marshal(map[string]any{
		"event_id":      eventID,
		"order_id":      o.ID,
		"user_id":       o.UserID,
		"restaurant_id": o.RestaurantID,
		"area":          o.Area,
		"total_santim":  o.TotalSantim,
		"item_count":    len(o.Items),
		"occurred_at":   o.CreatedAt,
		"items":         o.Items,
	})
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (event_id, aggregate_type, aggregate_id, event_type, payload, created_at)
		VALUES ($1, 'order', $2, 'order.created', $3, $4)
	`, eventID, o.ID, payload, o.CreatedAt)
	if err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// SetStatus updates the order status and appends an outbox event in the same transaction.
func (s *PostgresStore) SetStatus(ctx context.Context, id string, next Status) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevStatus, userID, restaurantID, area string
	var courierID *string
	var totalSantim int

	err = tx.QueryRow(ctx, `
		SELECT status, user_id, courier_id, restaurant_id, area, total_santim
		FROM orders
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&prevStatus, &userID, &courierID, &restaurantID, &area, &totalSantim)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}

	var o Order
	var statusStr string
	err = tx.QueryRow(ctx, `
		UPDATE orders
		SET status = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, user_id, courier_id, restaurant_id, area, status,
		          subtotal_santim, delivery_santim, service_santim, total_santim,
		          created_at, updated_at
	`, id, string(next)).Scan(
		&o.ID, &o.UserID, &o.CourierID, &o.RestaurantID, &o.Area, &statusStr,
		&o.SubtotalSantim, &o.DeliverySantim, &o.ServiceSantim, &o.TotalSantim,
		&o.CreatedAt, &o.UpdatedAt,
	)
	if err != nil {
		return Order{}, err
	}
	o.Status = Status(statusStr)

	courierVal := ""
	if courierID != nil {
		courierVal = *courierID
	}
	eventType := "order." + string(next)
	eventID := newID("ev")
	payload, err := json.Marshal(map[string]any{
		"event_id":        eventID,
		"order_id":        o.ID,
		"user_id":         userID,
		"restaurant_id":   restaurantID,
		"courier_id":      courierVal,
		"area":            area,
		"total_santim":    totalSantim,
		"previous_status": prevStatus,
		"next_status":     string(next),
		"occurred_at":     o.UpdatedAt,
	})
	if err != nil {
		return Order{}, err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO outbox_events (event_id, aggregate_type, aggregate_id, event_type, payload, created_at)
		VALUES ($1, 'order', $2, $3, $4, $5)
	`, eventID, o.ID, eventType, payload, o.UpdatedAt)
	if err != nil {
		return Order{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}

	items, err := s.itemsForOrders(ctx, []string{o.ID})
	if err != nil {
		return Order{}, err
	}
	o.Items = items[o.ID]
	if o.Items == nil {
		o.Items = []OrderItem{}
	}
	return o, nil
}
