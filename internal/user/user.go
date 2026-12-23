package user

import (
	"context"
	"errors"
)

// Role identifies the authorization role of a user account.
type Role string

const (
	RoleCustomer   Role = "customer"
	RoleCourier    Role = "courier"
	RoleRestaurant Role = "restaurant"
)

// ErrNotFound is returned when a user record does not exist in the store.
var ErrNotFound = errors.New("user not found")

// User represents an Addis Eats account across customer, courier, and restaurant roles.
type User struct {
	ID           string `json:"id"`
	Phone        string `json:"-"`
	Name         string `json:"name"`
	Role         Role   `json:"role"`
	PasswordHash string `json:"-"`
}

// Store defines persistence operations for users.
type Store interface {
	ByID(ctx context.Context, id string) (User, error)
	ByPhone(ctx context.Context, phone string) (User, error)
	Create(ctx context.Context, u User) error
}
