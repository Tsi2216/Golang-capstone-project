package order

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

// FreeDeliveryThresholdSantim is the order subtotal at or above which
// delivery becomes free (1500 ETB = 150000 santim).
const FreeDeliveryThresholdSantim = 150000

var (
	// ErrNotFound is returned when an order does not exist in the store.
	ErrNotFound = errors.New("order not found")
	// ErrInvalidArea is returned when an order specifies an unsupported Addis Ababa area.
	ErrInvalidArea = errors.New("unsupported delivery area")
	// ErrInvalidItems is returned when an order has no items or invalid quantities.
	ErrInvalidItems = errors.New("invalid order items")
)

var areaDeliveryFees = map[string]int{
	"Bole":      5000,
	"Kazanchis": 6000,
	"Piassa":    7500,
	"CMC":       10000,
}

// SupportedAreas returns the list of valid Addis Ababa delivery areas.
func SupportedAreas() []string {
	return []string{"Bole", "Kazanchis", "Piassa", "CMC"}
}

// IsSupportedArea reports whether area has a configured delivery fee.
func IsSupportedArea(area string) bool {
	_, ok := areaDeliveryFees[area]
	return ok
}

// OrderItem captures a line item with its unit price copied at order creation time.
type OrderItem struct {
	OrderID    string `json:"order_id"`
	DishID     string `json:"dish_id"`
	DishName   string `json:"dish_name"`
	Quantity   int    `json:"quantity"`
	UnitSantim int    `json:"unit_santim"`
}

// Order represents a customer food delivery order and its immutable fee snapshot.
type Order struct {
	ID             string      `json:"id"`
	UserID         string      `json:"user_id"`
	CourierID      *string     `json:"courier_id,omitempty"`
	RestaurantID   string      `json:"restaurant_id"`
	Area           string      `json:"area"`
	Status         Status      `json:"status"`
	Items          []OrderItem `json:"items"`
	SubtotalSantim int         `json:"subtotal_santim"`
	DeliverySantim int         `json:"delivery_santim"`
	ServiceSantim  int         `json:"service_santim"`
	TotalSantim    int         `json:"total_santim"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

// Filter scopes and filters order queries.
type Filter struct {
	UserID       string
	CourierID    string
	RestaurantID string
	Status       *Status
}

// Store defines persistence operations for orders.
type Store interface {
	ByID(ctx context.Context, id string) (Order, error)
	Page(ctx context.Context, f Filter, page, limit int) ([]Order, int, error)
	Create(ctx context.Context, o Order) error
	SetStatus(ctx context.Context, id string, s Status) (Order, error)
}

// ComputeFees calculates delivery, 5% truncated service fee, and total in integer santim.
func ComputeFees(subtotalSantim int, area string) (delivery, service, total int, ok bool) {
	fee, exists := areaDeliveryFees[area]
	if !exists || subtotalSantim < 0 {
		return 0, 0, 0, false
	}
	if subtotalSantim >= FreeDeliveryThresholdSantim {
		fee = 0
	}
	service = (subtotalSantim * 5) / 100 // integer division: truncated per Day 52 decision
	total = subtotalSantim + fee + service
	return fee, service, total, true
}

// NewOrder constructs a pending Order with server-computed santim totals.
func NewOrder(userID, restaurantID, area string, items []OrderItem) (Order, error) {
	if len(items) == 0 {
		return Order{}, ErrInvalidItems
	}
	if !IsSupportedArea(area) {
		return Order{}, ErrInvalidArea
	}

	id := newID("o")
	now := time.Now().UTC()
	copiedItems := make([]OrderItem, len(items))
	subtotal := 0

	for i, it := range items {
		if it.Quantity < 1 || it.Quantity > 20 || it.UnitSantim < 0 {
			return Order{}, ErrInvalidItems
		}
		it.OrderID = id
		copiedItems[i] = it
		subtotal += it.UnitSantim * it.Quantity
	}

	delivery, service, total, ok := ComputeFees(subtotal, area)
	if !ok {
		return Order{}, ErrInvalidArea
	}

	return Order{
		ID:             id,
		UserID:         userID,
		RestaurantID:   restaurantID,
		Area:           area,
		Status:         Pending,
		Items:          copiedItems,
		SubtotalSantim: subtotal,
		DeliverySantim: delivery,
		ServiceSantim:  service,
		TotalSantim:    total,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, nil
}

func newID(prefix string) string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b[:]))
}
