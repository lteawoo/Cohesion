package auth

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"taeu.kr/cohesion/internal/account"
)

type loginTestStore struct {
	account.Storer
	user account.User
}

func (s loginTestStore) CountAdmins(context.Context) (int, error) { return 1, nil }

func (s loginTestStore) GetRolePermissionKeys(context.Context, string) ([]string, error) {
	return nil, nil
}

func (s loginTestStore) GetUserByUsername(_ context.Context, username string) (*account.User, error) {
	if username != s.user.Username {
		return nil, sql.ErrNoRows
	}
	return &s.user, nil
}

func TestLoginLimiterHTTP(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("admin-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	accounts := account.NewService(loginTestStore{user: account.User{
		ID: 1, Username: "admin", PasswordHash: string(hash), Role: account.RoleAdmin, TokenVersion: 1,
	}})

	now := time.Now()
	handler := NewHandler(NewService(accounts, Config{Secret: "test", AccessTokenTTL: time.Minute, RefreshTTL: time.Minute}))
	handler.logins = newLoginLimiter(2, 5*time.Minute, func() time.Time { return now })
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	login := func(remote, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(body))
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-For", "198.51.100.10:"+remote)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("login from %s = %d, want %d: %s", remote, rec.Code, want, rec.Body)
		}
		return rec
	}

	const (
		missing = `{"username":"missing","password":"bad"}`
		wrong   = `{"username":"admin","password":"bad"}`
		good    = `{"username":"admin","password":"admin-password"}`
	)
	first := login("192.0.2.1:1001", missing, 401)
	second := login("192.0.2.1:1002", wrong, 401)
	if first.Body.String() != second.Body.String() {
		t.Fatalf("different credential errors: %q vs %q", first.Body, second.Body)
	}
	blocked := login("192.0.2.1:1003", good, 429)
	if got := blocked.Header().Get("Retry-After"); got != "300" {
		t.Fatalf("Retry-After = %q, want 300", got)
	}
	login("192.0.2.2:1001", wrong, 401)
	login("192.0.2.2:1002", good, 200)
	login("192.0.2.2:1003", wrong, 401)
	login("192.0.2.2:1004", wrong, 401)
	login("192.0.2.2:1005", wrong, 429)
	now = now.Add(5 * time.Minute)
	login("192.0.2.1:1004", good, 200)
}

func TestLoginLimiterReservesSlotsForConcurrentRequests(t *testing.T) {
	limiter := newLoginLimiter(2, time.Minute, time.Now)
	const ip = "192.0.2.1"
	var group sync.WaitGroup
	admitted := make(chan *loginBucket, 10)
	for range cap(admitted) {
		group.Go(func() {
			if bucket, _ := limiter.begin(ip); bucket != nil {
				admitted <- bucket
			}
		})
	}
	group.Wait()
	close(admitted)
	if len(admitted) != 2 {
		t.Fatalf("admitted %d concurrent requests, want 2", len(admitted))
	}
	for bucket := range admitted {
		limiter.finish(ip, bucket, context.Canceled)
	}
	if bucket, _ := limiter.begin(ip); bucket == nil {
		t.Fatal("non-credential failures consumed the retry budget")
	}
}
