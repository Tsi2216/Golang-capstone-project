package complaint

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrNotFound is returned when a complaint ID does not exist.
var ErrNotFound = errors.New("complaint not found")

// Complaint represents a customer complaint tied to an order.
type Complaint struct {
	ID        string    `json:"id"`
	OrderID   string    `json:"order_id"`
	UserID    string    `json:"user_id"`
	Text      string    `json:"text"`
	Category  string    `json:"category"`
	CreatedAt time.Time `json:"created_at"`
}

// Store defines complaint persistence operations.
type Store interface {
	ByID(ctx context.Context, id string) (Complaint, error)
	Create(ctx context.Context, c Complaint) error
	SetCategory(ctx context.Context, id, category string) error
}

// New constructs a Complaint awaiting background triage.
func New(orderID, userID, text string) Complaint {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return Complaint{
		ID:        fmt.Sprintf("c-%s", hex.EncodeToString(b[:])),
		OrderID:   orderID,
		UserID:    userID,
		Text:      text,
		Category:  "pending",
		CreatedAt: time.Now().UTC(),
	}
}

// MemoryStore is a mutex-guarded in-memory complaint store.
type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]Complaint
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{items: make(map[string]Complaint)}
}

// ByID returns a copy of the complaint or ErrNotFound.
func (s *MemoryStore) ByID(_ context.Context, id string) (Complaint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	c, ok := s.items[id]
	if !ok {
		return Complaint{}, ErrNotFound
	}
	return c, nil
}

// Create stores a new complaint.
func (s *MemoryStore) Create(_ context.Context, c Complaint) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.items[c.ID] = c
	return nil
}

// SetCategory updates a complaint's triaged category.
func (s *MemoryStore) SetCategory(_ context.Context, id, category string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.items[id]
	if !ok {
		return ErrNotFound
	}
	c.Category = category
	s.items[id] = c
	return nil
}
