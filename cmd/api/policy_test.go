package main

import (
	"testing"

	"github.com/tsion/addis-eats-api/internal/auth"
	"github.com/tsion/addis-eats-api/internal/menu"
	"github.com/tsion/addis-eats-api/internal/order"
	"github.com/tsion/addis-eats-api/internal/user"
)

func TestOrderPolicy(t *testing.T) {
	app := &application{}
	dawit := "u-dawit"
	o := order.Order{
		ID:           "o-1",
		UserID:       "u-almaz",
		CourierID:    &dawit,
		RestaurantID: "u-kategna",
	}
	unassigned := order.Order{
		ID:           "o-2",
		UserID:       "u-almaz",
		CourierID:    nil,
		RestaurantID: "u-kategna",
	}

	cases := []struct {
		name   string
		claims auth.Claims
		order  order.Order
		want   bool
	}{
		{"customer owns order", auth.Claims{Sub: "u-almaz", Role: user.RoleCustomer}, o, true},
		{"other customer denied", auth.Claims{Sub: "u-bekele", Role: user.RoleCustomer}, o, false},
		{"assigned courier allowed", auth.Claims{Sub: "u-dawit", Role: user.RoleCourier}, o, true},
		{"other courier denied", auth.Claims{Sub: "u-solomon", Role: user.RoleCourier}, o, false},
		{"courier on unassigned order denied", auth.Claims{Sub: "u-dawit", Role: user.RoleCourier}, unassigned, false},
		{"owning restaurant allowed", auth.Claims{Sub: "u-kategna", Role: user.RoleRestaurant}, o, true},
		{"other restaurant denied", auth.Claims{Sub: "u-yod", Role: user.RoleRestaurant}, o, false},
		{"unknown role denied by default", auth.Claims{Sub: "u-almaz", Role: user.Role("admin")}, o, false},
		{"empty claims denied", auth.Claims{}, o, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := app.canView(tc.claims, tc.order); got != tc.want {
				t.Fatalf("canView = %v, want %v", got, tc.want)
			}
			if got := app.canModify(tc.claims, tc.order); got != tc.want {
				t.Fatalf("canModify = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDishPolicy(t *testing.T) {
	app := &application{}
	d := menu.Dish{ID: "d1", RestaurantID: "u-kategna"}

	if !app.canModifyDish(auth.Claims{Sub: "u-kategna", Role: user.RoleRestaurant}, d) {
		t.Fatal("expected owning restaurant to modify dish")
	}
	if app.canModifyDish(auth.Claims{Sub: "u-yod", Role: user.RoleRestaurant}, d) {
		t.Fatal("expected other restaurant to be denied")
	}
	if app.canModifyDish(auth.Claims{Sub: "u-kategna", Role: user.RoleCustomer}, d) {
		t.Fatal("expected non-restaurant role to be denied")
	}
}
