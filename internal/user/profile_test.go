package user

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestProfileRoutesShareLegacyAccount(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewUserService(repo, ServiceConfig{JWTSecret: []byte("profile-test-secret"), AccessTokenDuration: time.Hour})
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)

	account := &User{ID: "legacy-user", Email: "legacy@example.com", FullName: "Legacy User", IsActive: true}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	token, err := svc.GenerateJWT(account)
	if err != nil {
		t.Fatal(err)
	}

	serveUserRequest(t, mux, http.MethodGet, "/api/v1/user/profile", "", "", http.StatusUnauthorized)
	serveUserRequest(t, mux, http.MethodPost, "/api/v1/users/profile", token,
		`{"full_name":"  Current Name  ","bio":"original bio","avatar_url":"https://example.com/avatar"}`, http.StatusCreated)
	serveUserRequest(t, mux, http.MethodPut, "/api/v1/user/profile", token, `{"bio":"revised bio"}`, http.StatusOK)
	for _, path := range []string{"/api/v1/user/profile", "/api/v1/users/me"} {
		result := serveUserRequest(t, mux, http.MethodGet, path, token, "", http.StatusOK)
		var profile UserResponse
		if err := json.NewDecoder(result.Body).Decode(&profile); err != nil {
			t.Fatal(err)
		}
		if profile.ID != account.ID || profile.FullName != "Current Name" || profile.Status != "active" ||
			profile.Bio != "revised bio" || profile.AvatarURL != "" {
			t.Errorf("%s returned unexpected legacy profile: %+v", path, profile)
		}
	}
	serveUserRequest(t, mux, http.MethodDelete, "/api/v1/user/account", token, "", http.StatusOK)
	serveUserRequest(t, mux, http.MethodGet, "/api/v1/users/me", token, "", http.StatusUnauthorized)
}
