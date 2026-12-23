package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/tsion/addis-eats-api/internal/user"
)

const (
	AccessTokenTTL  = 15 * time.Minute
	RefreshTokenTTL = 7 * 24 * time.Hour
)

var (
	ErrInvalidToken = errors.New("invalid or expired token")
	ErrTokenReused  = errors.New("refresh token reuse detected")
)

// Claims holds the verified identity extracted from an access JWT.
type Claims struct {
	Sub  string    `json:"sub"`
	Role user.Role `json:"role"`
	jwt.RegisteredClaims
}

// TokenPair is returned on login and refresh.
type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

type refreshRecord struct {
	Hash      string
	UserID    string
	Role      user.Role
	ExpiresAt time.Time
	Used      bool
}

// RefreshStore persists hashed refresh tokens and detects reuse.
type RefreshStore interface {
	Save(ctx context.Context, hash, userID string, role user.Role, expiresAt time.Time) error
	Consume(ctx context.Context, hash string) (userID string, role user.Role, err error)
}

// MemoryRefreshStore is a mutex-guarded in-memory RefreshStore.
type MemoryRefreshStore struct {
	mu      sync.Mutex
	records map[string]refreshRecord
}

// NewMemoryRefreshStore creates an empty refresh token store.
func NewMemoryRefreshStore() *MemoryRefreshStore {
	return &MemoryRefreshStore{
		records: make(map[string]refreshRecord),
	}
}

// Save stores a hashed refresh token.
func (s *MemoryRefreshStore) Save(_ context.Context, hash, userID string, role user.Role, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.records[hash] = refreshRecord{
		Hash:      hash,
		UserID:    userID,
		Role:      role,
		ExpiresAt: expiresAt,
	}
	return nil
}

// Consume validates a refresh token hash, marks it used, and revokes all user
// tokens if reuse of an already-rotated token is attempted.
func (s *MemoryRefreshStore) Consume(_ context.Context, hash string) (string, user.Role, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.records[hash]
	if !ok {
		return "", "", ErrInvalidToken
	}
	if rec.Used {
		// Reuse detected: invalidate all active refresh tokens for this user.
		for k, r := range s.records {
			if r.UserID == rec.UserID {
				r.Used = true
				s.records[k] = r
			}
		}
		return "", "", ErrTokenReused
	}
	if time.Now().UTC().After(rec.ExpiresAt) {
		return "", "", ErrInvalidToken
	}
	rec.Used = true
	s.records[hash] = rec
	return rec.UserID, rec.Role, nil
}

// Service issues and verifies HS256 JWT access tokens and rotating refresh tokens.
type Service struct {
	secret  []byte
	refresh RefreshStore
	now     func() time.Time
}

// NewService constructs an auth Service; secret must be non-empty.
func NewService(secret string, refresh RefreshStore) (*Service, error) {
	if secret == "" {
		return nil, errors.New("JWT_SECRET is required")
	}
	return &Service{
		secret:  []byte(secret),
		refresh: refresh,
		now:     func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewAccessToken signs a short-lived HS256 JWT for the given user.
func (s *Service) NewAccessToken(userID string, role user.Role) (string, error) {
	now := s.now()
	claims := Claims{
		Sub:  userID,
		Role: role,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenTTL)),
		},
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(s.secret)
}

// NewPair issues an access JWT and a persisted opaque refresh token.
func (s *Service) NewPair(ctx context.Context, userID string, role user.Role) (TokenPair, error) {
	access, err := s.NewAccessToken(userID, role)
	if err != nil {
		return TokenPair{}, fmt.Errorf("sign access token: %w", err)
	}

	rawRefresh, err := randomHex(32)
	if err != nil {
		return TokenPair{}, fmt.Errorf("generate refresh token: %w", err)
	}
	hash := hashToken(rawRefresh)
	if err := s.refresh.Save(ctx, hash, userID, role, s.now().Add(RefreshTokenTTL)); err != nil {
		return TokenPair{}, fmt.Errorf("save refresh token: %w", err)
	}

	return TokenPair{
		AccessToken:  access,
		RefreshToken: rawRefresh,
		TokenType:    "Bearer",
		ExpiresIn:    int(AccessTokenTTL.Seconds()),
	}, nil
}

// Rotate consumes a valid refresh token and issues a new TokenPair.
func (s *Service) Rotate(ctx context.Context, rawRefresh string) (TokenPair, error) {
	if rawRefresh == "" {
		return TokenPair{}, ErrInvalidToken
	}
	userID, role, err := s.refresh.Consume(ctx, hashToken(rawRefresh))
	if err != nil {
		return TokenPair{}, err
	}
	return s.NewPair(ctx, userID, role)
}

// Verify parses and validates an HS256 access token, enforcing algorithm pinning.
func (s *Service) Verify(tokenString string) (Claims, error) {
	var claims Claims
	token, err := jwt.ParseWithClaims(
		tokenString,
		&claims,
		func(t *jwt.Token) (any, error) {
			return s.secret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(s.now),
	)
	if err != nil || !token.Valid || claims.Sub == "" {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
