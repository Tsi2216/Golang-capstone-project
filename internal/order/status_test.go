package order

import (
	"fmt"
	"testing"

	"github.com/tsion/addis-eats-api/internal/user"
)

func TestTransitionGrid(t *testing.T) {
	roles := []user.Role{user.RoleCustomer, user.RoleCourier, user.RoleRestaurant}

	expectedAllowed := map[transition]bool{
		{Pending, Cancelled, user.RoleCustomer}:   true,
		{Pending, Accepted, user.RoleRestaurant}:  true,
		{Pending, Rejected, user.RoleRestaurant}:  true,
		{Accepted, Preparing, user.RoleRestaurant}: true,
		{Preparing, OnTheWay, user.RoleCourier}:   true,
		{OnTheWay, Delivered, user.RoleCourier}:   true,
	}

	permittedCount := 0
	totalCombos := 0

	for _, from := range AllStatuses {
		for _, to := range AllStatuses {
			for _, role := range roles {
				totalCombos++
				name := fmt.Sprintf("%s->%s/%s", from, to, role)
				t.Run(name, func(t *testing.T) {
					want := expectedAllowed[transition{from: from, to: to, role: role}]
					got := CanTransition(from, to, role)
					if got != want {
						t.Fatalf("CanTransition(%s, %s, %s) = %v, want %v", from, to, role, got, want)
					}
				})
				if CanTransition(from, to, role) {
					permittedCount++
				}
			}
		}
	}

	if totalCombos != 147 {
		t.Fatalf("expected 147 combinations (7x7x3), checked %d", totalCombos)
	}
	if permittedCount != 6 {
		t.Fatalf("expected exactly 6 permitted transitions, got %d", permittedCount)
	}
}
