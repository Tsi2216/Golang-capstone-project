package order

import "github.com/tsion/addis-eats-api/internal/user"

// Status represents a stage in the Addis Eats order lifecycle.
type Status string

const (
	Pending   Status = "pending"
	Accepted  Status = "accepted"
	Preparing Status = "preparing"
	OnTheWay  Status = "on_the_way"
	Delivered Status = "delivered"
	Cancelled Status = "cancelled"
	Rejected  Status = "rejected"
)

// AllStatuses enumerates every defined order status.
var AllStatuses = []Status{
	Pending,
	Accepted,
	Preparing,
	OnTheWay,
	Delivered,
	Cancelled,
	Rejected,
}

// IsValidStatus reports whether s is a recognized lifecycle status.
func IsValidStatus(s Status) bool {
	for _, st := range AllStatuses {
		if s == st {
			return true
		}
	}
	return false
}

type transition struct {
	from Status
	to   Status
	role user.Role
}

// allowed encodes the complete deny-by-default transition table.
var allowed = map[transition]bool{
	{Pending, Cancelled, user.RoleCustomer}:   true,
	{Pending, Accepted, user.RoleRestaurant}:  true,
	{Pending, Rejected, user.RoleRestaurant}:  true,
	{Accepted, Preparing, user.RoleRestaurant}: true,
	{Preparing, OnTheWay, user.RoleCourier}:   true,
	{OnTheWay, Delivered, user.RoleCourier}:   true,
}

// CanTransition reports whether role may move an order from from to to.
func CanTransition(from, to Status, role user.Role) bool {
	return allowed[transition{from: from, to: to, role: role}]
}
