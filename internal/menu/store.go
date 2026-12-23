package menu

import (
	"context"
	"sort"
	"sync"
)

// MemoryStore is a mutex-guarded in-memory Store returning value copies.
type MemoryStore struct {
	mu     sync.RWMutex
	dishes map[string]Dish
}

// NewMemoryStore creates an empty dish store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		dishes: make(map[string]Dish),
	}
}

// ByID returns a copy of the requested dish or ErrNotFound.
func (s *MemoryStore) ByID(_ context.Context, id string) (Dish, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	d, ok := s.dishes[id]
	if !ok {
		return Dish{}, ErrNotFound
	}
	return d, nil
}

// ByIDs fetches all requested dishes in a single lock acquisition.
func (s *MemoryStore) ByIDs(_ context.Context, ids []string) (map[string]Dish, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]Dish, len(ids))
	for _, id := range ids {
		if d, ok := s.dishes[id]; ok {
			out[id] = d
		}
	}
	return out, nil
}

// Page returns filtered dishes for the given 1-based page and limit alongside the
// total matching count for honest pagination metadata.
func (s *MemoryStore) Page(_ context.Context, f Filter, page, limit int) ([]Dish, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	matched := make([]Dish, 0, len(s.dishes))
	for _, d := range s.dishes {
		if f.RestaurantID != "" && d.RestaurantID != f.RestaurantID {
			continue
		}
		if f.IsFasting != nil && d.IsFasting != *f.IsFasting {
			continue
		}
		if f.Available != nil && d.IsAvailable != *f.Available {
			continue
		}
		matched = append(matched, d)
	}

	sort.Slice(matched, func(i, j int) bool {
		return matched[i].ID < matched[j].ID
	})

	total := len(matched)
	start := (page - 1) * limit
	if start >= total {
		return []Dish{}, total, nil
	}
	end := start + limit
	if end > total {
		end = total
	}
	out := make([]Dish, end-start)
	copy(out, matched[start:end])
	return out, total, nil
}

// Create inserts a new dish into the store.
func (s *MemoryStore) Create(_ context.Context, d Dish) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.dishes[d.ID] = d
	return nil
}

// Update replaces an existing dish record or returns ErrNotFound.
func (s *MemoryStore) Update(_ context.Context, d Dish) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.dishes[d.ID]; !ok {
		return ErrNotFound
	}
	s.dishes[d.ID] = d
	return nil
}
