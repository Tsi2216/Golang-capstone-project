package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tsion/addis-eats-api/internal/user"
)

func TestTokenLifecycleAndRotation(t *testing.T) {
	svc, err := NewService("test-secret-key-for-unit-tests", NewMemoryRefreshStore())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	ctx := context.Background()
	pair1, err := svc.NewPair(ctx, "u-almaz", user.RoleCustomer)
	if err != nil {
		t.Fatalf("NewPair: %v", err)
	}

	claims, err := svc.Verify(pair1.AccessToken)
	if err != nil {
		t.Fatalf("Verify valid token: %v", err)
	}
	if claims.Sub != "u-almaz" || claims.Role != user.RoleCustomer {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Rotate once: succeeds.
	pair2, err := svc.Rotate(ctx, pair1.RefreshToken)
	if err != nil {
		t.Fatalf("Rotate first use: %v", err)
	}
	if pair2.RefreshToken == pair1.RefreshToken {
		t.Fatal("expected rotated refresh token to differ")
	}

	// Reuse old refresh token: must fail and revoke active token.
	if _, err := svc.Rotate(ctx, pair1.RefreshToken); !errors.Is(err, ErrTokenReused) {
		t.Fatalf("expected ErrTokenReused on replay, got %v", err)
	}
	if _, err := svc.Rotate(ctx, pair2.RefreshToken); err == nil {
		t.Fatal("expected pair2 to be invalidated after replay detection")
	}
}

func TestVerifyRejectsExpiredAndWrongSecret(t *testing.T) {
	svc, _ := NewService("secret-one", NewMemoryRefreshStore())
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }

	tok, err := svc.NewAccessToken("u-almaz", user.RoleCustomer)
	if err != nil {
		t.Fatalf("NewAccessToken: %v", err)
	}

	// Advance past TTL.
	svc.now = func() time.Time { return now.Add(AccessTokenTTL + time.Minute) }
	if _, err := svc.Verify(tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for expired token, got %v", err)
	}

	// Wrong secret rejected.
	otherSvc, _ := NewService("secret-two", NewMemoryRefreshStore())
	if _, err := otherSvc.Verify(tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for wrong secret, got %v", err)
	}
}
