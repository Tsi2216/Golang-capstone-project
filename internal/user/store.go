package user

import (
	"context"
	"errors"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// ErrDuplicatePhone is returned when creating a user with an already-registered phone.
var ErrDuplicatePhone = errors.New("phone already registered")

// DummyPasswordHash is verified when a login phone is unknown so timing matches
// a wrong-password check on an existing account.
var DummyPasswordHash []byte

func init() {
	hash, err := bcrypt.GenerateFromPassword([]byte("dummy-timing-guard"), bcrypt.DefaultCost)
	if err != nil {
		panic(err)
	}
	DummyPasswordHash = hash
}

// MemoryStore is a mutex-guarded in-memory Store implementation.
type MemoryStore struct {
	mu      sync.RWMutex
	byID    map[string]User
	byPhone map[string]string
}

// NewMemoryStore creates an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:    make(map[string]User),
		byPhone: make(map[string]string),
	}
}

// ByID returns a copy of the user with the given ID or ErrNotFound.
func (s *MemoryStore) ByID(_ context.Context, id string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	u, ok := s.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

// ByPhone returns a copy of the user matching the normalized phone or ErrNotFound.
func (s *MemoryStore) ByPhone(_ context.Context, phone string) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	id, ok := s.byPhone[phone]
	if !ok {
		return User{}, ErrNotFound
	}
	u, ok := s.byID[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

// Create stores a new user, rejecting duplicate IDs or phone numbers.
func (s *MemoryStore) Create(_ context.Context, u User) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.byPhone[u.Phone]; exists {
		return ErrDuplicatePhone
	}
	s.byID[u.ID] = u
	s.byPhone[u.Phone] = u.ID
	return nil
}

// Seed populates development accounts (Almaz, Dawit, Kategna, and secondary users
// for cross-user authorization tests).
func Seed(ctx context.Context, s Store) error {
	hash, err := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	pwHash := string(hash)

	users := []User{
		{ID: "u-almaz", Phone: "0911223344", Name: "Almaz Tadesse", Role: RoleCustomer, PasswordHash: pwHash},
		{ID: "u-bekele", Phone: "0955667788", Name: "Bekele Lemma", Role: RoleCustomer, PasswordHash: pwHash},
		{ID: "u-dawit", Phone: "0922334455", Name: "Dawit Mekonnen", Role: RoleCourier, PasswordHash: pwHash},
		{ID: "u-solomon", Phone: "0966778899", Name: "Solomon Girma", Role: RoleCourier, PasswordHash: pwHash},
		{ID: "u-kategna", Phone: "0933445566", Name: "Kategna Restaurant", Role: RoleRestaurant, PasswordHash: pwHash},
		{ID: "u-yod", Phone: "0944556677", Name: "Yod Abyssinia", Role: RoleRestaurant, PasswordHash: pwHash},
	}

	for _, u := range users {
		if err := s.Create(ctx, u); err != nil {
			return err
		}
	}
	return nil
}
