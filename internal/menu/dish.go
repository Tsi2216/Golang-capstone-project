package menu

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
)

// ErrNotFound is returned when a dish does not exist in the store.
var ErrNotFound = errors.New("dish not found")

// Dish represents a menu item belonging to a single restaurant.
type Dish struct {
	ID           string `json:"id"`
	RestaurantID string `json:"restaurant_id"`
	Name         string `json:"name"`
	PriceSantim  int    `json:"price_santim"`
	IsFasting    bool   `json:"is_fasting"`
	IsAvailable  bool   `json:"is_available"`
	ImageKey     string `json:"-"`
	ImageType    string `json:"-"`
	ImageURL     string `json:"image_url,omitempty"`
}

// Filter specifies optional dish query filters. Pointer booleans distinguish
// "absent" from "false".
type Filter struct {
	RestaurantID string
	IsFasting    *bool
	Available    *bool
}

// DishReader provides read access to dishes for catalogue and order computation.
type DishReader interface {
	ByID(ctx context.Context, id string) (Dish, error)
	ByIDs(ctx context.Context, ids []string) (map[string]Dish, error)
	Page(ctx context.Context, f Filter, page, limit int) ([]Dish, int, error)
}

// Store defines full dish persistence operations.
type Store interface {
	DishReader
	Create(ctx context.Context, d Dish) error
	Update(ctx context.Context, d Dish) error
}

// NewDish constructs a valid Dish with a random non-enumerable ID.
func NewDish(restaurantID, name string, priceSantim int, isFasting bool) Dish {
	return Dish{
		ID:           newID("d"),
		RestaurantID: restaurantID,
		Name:         name,
		PriceSantim:  priceSantim,
		IsFasting:    isFasting,
		IsAvailable:  true,
	}
}

func newID(prefix string) string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b[:]))
}
