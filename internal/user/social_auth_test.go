package user

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGoogleAuthRouteLinksExistingAccount(t *testing.T) {
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = googleTokenInfoTransport{t: t}

	repo := NewMockUserRepository()
	svc := NewUserService(repo, ServiceConfig{
		JWTSecret: []byte("social-test-secret"), AccessTokenDuration: time.Hour, RefreshTokenDuration: time.Hour,
	})
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)
	account := &User{ID: "existing-user", Email: "learner@example.com", FullName: "Existing Name", IsActive: true}
	if err := repo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}

	response := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/google", "",
		`{"id_token":"google-id-token","fcm_token":"legacy-device"}`, http.StatusOK)
	var result AuthResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.User == nil || result.User.ID != account.ID || result.User.FullName != "Existing Name" ||
		result.User.AvatarURL != "https://example.com/avatar" || result.FCMToken != "legacy-device" || result.DeviceToken != "legacy-device" {
		t.Fatal("Google login did not preserve the existing account or populate its avatar and device fields")
	}
	if session, err := repo.GetSessionByRefreshToken(t.Context(), result.RefreshToken); err != nil || session.UserID != account.ID {
		t.Fatalf("Google login did not persist the linked account session: %v", err)
	}
}

type googleTokenInfoTransport struct{ t *testing.T }

func (transport googleTokenInfoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL.Host != "oauth2.googleapis.com" || req.URL.Path != "/tokeninfo" ||
		req.URL.Query().Get("id_token") != "google-id-token" {
		transport.t.Errorf("unexpected Google token info request: %s %s", req.Method, req.URL)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body: io.NopCloser(strings.NewReader(
			`{"sub":"google-learner","email":"Learner@Example.com","email_verified":true,"name":"Google Name","picture":"https://example.com/avatar"}`,
		)),
	}, nil
}
