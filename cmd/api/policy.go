package main

import (
	"github.com/tsion/addis-eats-api/internal/auth"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/user"
)

// canView decides whether the authenticated caller may view order o.
func (app *application) canView(c auth.Claims, o order.Order) bool {
	switch c.Role {
	case user.RoleCustomer:
		return o.UserID == c.Sub
	case user.RoleCourier:
		return o.CourierID != nil && *o.CourierID == c.Sub
	case user.RoleRestaurant:
		return o.RestaurantID == c.Sub
	}
	return false // deny by default
}

// canModify decides whether the authenticated caller may attempt a transition on order o.
// Kept separate from canView so read and write ownership can diverge cleanly later.
func (app *application) canModify(c auth.Claims, o order.Order) bool {
	switch c.Role {
	case user.RoleCustomer:
		return o.UserID == c.Sub
	case user.RoleCourier:
		return o.CourierID != nil && *o.CourierID == c.Sub
	case user.RoleRestaurant:
		return o.RestaurantID == c.Sub
	}
	return false // deny by default
}

// canModifyDish decides whether the authenticated caller owns dish d.
func (app *application) canModifyDish(c auth.Claims, d menu.Dish) bool {
	if c.Role != user.RoleRestaurant {
		return false
	}
	return d.RestaurantID == c.Sub
}
