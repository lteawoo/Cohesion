package account

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

type authenticationStore struct {
	Storer
	err error
}

func (s authenticationStore) GetUserByUsername(context.Context, string) (*User, error) {
	return nil, s.err
}

func TestAuthenticateMissingUserAndStoreError(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyPasswordHash))
	if err != nil || cost != bcrypt.DefaultCost {
		t.Fatalf("dummy hash cost = %d, %v", cost, err)
	}
	// Even a password matching the dummy hash must fail for a missing user.
	password := "cohesion-dummy"
	if err := bcrypt.CompareHashAndPassword([]byte(dummyPasswordHash), []byte(password)); err != nil {
		t.Fatal(err)
	}
	svc := NewService(authenticationStore{err: sql.ErrNoRows})
	if ok, err := svc.Authenticate(t.Context(), "missing", password); ok || err != nil {
		t.Fatalf("missing user: authenticated=%t err=%v", ok, err)
	}
	storeErr := errors.New("store unavailable")
	svc = NewService(authenticationStore{err: storeErr})
	if ok, err := svc.Authenticate(t.Context(), "admin", password); ok || !errors.Is(err, storeErr) {
		t.Fatalf("store error: authenticated=%t err=%v", ok, err)
	}
}
