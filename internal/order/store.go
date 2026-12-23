package order

import (
	"context"
	"sort"
	"sync"
	"time"
)

// MemoryStore is a mutex-guarded in-memory Store returning deep copies so no
// slice backing array or pointer escapes the mutex.
type MemoryStore struct {
	mu     sync.RWMutex
	orders map[string]Order
}

// NewMemoryStore creates an empty order store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		orders: make(map[string]Order),
	}
}

func cloneOrder(o Order) Order {
	if o.CourierID != nil {
		cid := *o.CourierID
		o.CourierID = &cid
	}
	if o.Items != nil {
		items := make([]OrderItem, len(o.Items))
		copy(items, o.Items)
		o.Items = items
	}
	return o
}

// ByID returns a deep copy of the order with id or ErrNotFound.
func (s *MemoryStore) ByID(_ context.Context, id string) (Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	return cloneOrder(o), nil
}

// Page returns a scoped, filtered page of orders and the matching total count.
func (s *MemoryStore) Page(_ context.Context, f Filter, page, limit int) ([]Order, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	matched := make([]Order, 0, len(s.orders))
	for _, o := range s.orders {
		if f.UserID != "" && o.UserID != f.UserID {
			continue
		}
		if f.CourierID != "" && (o.CourierID == nil || *o.CourierID != f.CourierID) {
			continue
		}
		if f.RestaurantID != "" && o.RestaurantID != f.RestaurantID {
			continue
		}
		if f.Status != nil && o.Status != *f.Status {
			continue
		}
		matched = append(matched, cloneOrder(o))
	}

	sort.Slice(matched, func(i, j int) bool {
		if matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].ID < matched[j].ID
		}
		return matched[i].CreatedAt.After(matched[j].CreatedAt)
	})

	total := len(matched)
	start := (page - 1) * limit
	if start >= total {
		return []Order{}, total, nil
	}
	end := start + limit
	if end > total {
		end = total
	}
	out := make([]Order, end-start)
	copy(out, matched[start:end])
	return out, total, nil
}

// Create stores a deep copy of o.
func (s *MemoryStore) Create(_ context.Context, o Order) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.orders[o.ID] = cloneOrder(o)
	return nil
}

// SetStatus updates the order status and timestamp, returning the updated copy.
func (s *MemoryStore) SetStatus(_ context.Context, id string, next Status) (Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, ok := s.orders[id]
	if !ok {
		return Order{}, ErrNotFound
	}
	o.Status = next
	o.UpdatedAt = time.Now().UTC()
	s.orders[id] = o
	return cloneOrder(o), nil
}
