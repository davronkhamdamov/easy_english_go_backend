package user

import (
	"net/http"
	"testing"
	"time"
)

func TestDeletionDisablesAccountBeforeRetry(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewUserService(repo, ServiceConfig{
		JWTSecret: []byte("deletion-test-key"), AccessTokenDuration: time.Hour, RefreshTokenDuration: time.Hour,
	})
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)
	account := &User{ID: "deletion-test", Email: "delete@example.test", PasswordHash: "existing-hash", IsActive: true}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	session, err := svc.createAuthResponse(t.Context(), account, "", "")
	if err != nil {
		t.Fatal(err)
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })

	attempts := 0
	http.DefaultTransport = firebaseTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodDelete || req.URL.Path != "/internal/accounts/deletion-test/" ||
			req.Header.Get("X-Gateway-Secret") != "test-deletion-secret" {
			t.Fatalf("unexpected account cleanup request")
		}
		attempts++
		status := http.StatusServiceUnavailable
		if attempts == 2 {
			status = http.StatusNoContent
		}
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})
	svc.ConfigureAccountDeletion("http://django.test", "test-deletion-secret", nil)

	serveUserRequest(t, mux, http.MethodDelete, "/api/v1/user/account", session.AccessToken, "", http.StatusServiceUnavailable)
	serveUserRequest(t, mux, http.MethodGet, "/api/v1/users/me", session.AccessToken, "", http.StatusUnauthorized)
	if _, err := svc.RefreshToken(t.Context(), session.RefreshToken); err == nil {
		t.Fatal("the refresh session remained valid after deletion started")
	}
	serveUserRequest(t, mux, http.MethodDelete, "/api/v1/user/account", session.AccessToken, "", http.StatusOK)
	serveUserRequest(t, mux, http.MethodDelete, "/api/v1/user/account", session.AccessToken, "", http.StatusOK)
	if attempts != 2 {
		t.Fatalf("expected two Django calls, got %d", attempts)
	}
	if err := repo.Create(t.Context(), account); err == nil {
		t.Fatal("a deleted account ID could be recreated immediately")
	}
}
