package user

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"easy/internal/notification"
)

func TestSessionRoutesRefreshAndLogout(t *testing.T) {
	ctx := t.Context()
	repo := NewMemoryRepository()
	notifRepo := notification.NewMemoryRepository()
	notifService := notification.NewNotificationService(notifRepo, nil, nil, nil)
	svc := NewUserService(repo, ServiceConfig{
		JWTSecret: []byte("session-test-secret"), AccessTokenDuration: time.Hour, RefreshTokenDuration: time.Hour,
	}, notifService)
	mux := http.NewServeMux()
	NewUserHandler(svc).RegisterRoutes(mux)

	registration := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/register", "",
		`{"email":"session@example.com","password":"password123","full_name":"Session Test"}`, http.StatusCreated)
	var registered AuthResponse
	if err := json.NewDecoder(registration.Body).Decode(&registered); err != nil {
		t.Fatal(err)
	}
	login := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/login", "",
		`{"email":"session@example.com","password":"password123","fcm_token":"legacy-device"}`, http.StatusOK)
	if strings.Contains(login.Body.String(), "legacy-device") {
		t.Fatal("login returned the supplied device token")
	}
	var loggedIn AuthResponse
	if err := json.NewDecoder(login.Body).Decode(&loggedIn); err != nil {
		t.Fatal(err)
	}
	if loggedIn.User.ID != registered.User.ID || loggedIn.RefreshToken == "" || loggedIn.RefreshToken == registered.RefreshToken {
		t.Fatal("login returned unexpected identity or session fields")
	}
	stored, err := repo.GetSessionByRefreshToken(ctx, loggedIn.RefreshToken)
	if err != nil || stored.UserID != loggedIn.User.ID || stored.UserAgent != "user-http-test" {
		t.Fatalf("login session was not persisted with request metadata: %v", err)
	}
	devices, err := notifService.GetUserDeviceTokens(ctx, loggedIn.User.ID)
	if err != nil || len(devices) != 1 || devices[0].DeviceToken != "legacy-device" || devices[0].Platform != "android" {
		t.Fatalf("login did not register the legacy device token: %v, %v", devices, err)
	}

	refreshBody := `{"refresh_token":"` + loggedIn.RefreshToken + `"}`
	refresh := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/refresh", "", refreshBody, http.StatusOK)
	var refreshed AuthResponse
	if err := json.NewDecoder(refresh.Body).Decode(&refreshed); err != nil {
		t.Fatal(err)
	}
	if refreshed.RefreshToken != loggedIn.RefreshToken || refreshed.TokenType != "Bearer" || refreshed.ExpiresIn != 3600 {
		t.Fatal("refresh did not preserve the session and access token settings")
	}
	serveUserRequest(t, mux, http.MethodGet, "/api/v1/users/me", refreshed.AccessToken, "", http.StatusOK)
	registeredDeviceLogin := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/login", "",
		`{"email":"session@example.com","password":"password123"}`, http.StatusOK)
	if strings.Contains(registeredDeviceLogin.Body.String(), "legacy-device") {
		t.Fatal("login returned a previously registered device token")
	}
	serveUserRequest(t, mux, http.MethodPost, "/api/v1/users/device-token", refreshed.AccessToken,
		`{"device_token":"legacy-device","platform":"ios"}`, http.StatusOK)
	devices, err = notifService.GetUserDeviceTokens(ctx, loggedIn.User.ID)
	if err != nil || len(devices) != 1 || devices[0].DeviceToken != "legacy-device" || devices[0].Platform != "ios" {
		t.Fatalf("device registration did not update the token: %v, %v", devices, err)
	}
	queued, err := notifRepo.ListUserNotifications(ctx, loggedIn.User.ID, 10, 0)
	if err != nil || len(queued) != 0 {
		t.Fatalf("expected no pushes from login, refresh, or device registration, got %d: %v", len(queued), err)
	}

	for range 2 {
		serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/logout", "", refreshBody, http.StatusOK)
	}
	revoked := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/refresh", "", refreshBody, http.StatusUnauthorized)
	var failure map[string]string
	if err := json.NewDecoder(revoked.Body).Decode(&failure); err != nil || failure["error"] != "Invalid or expired refresh token" {
		t.Fatalf("unexpected revoked-session error: %v, %v", failure, err)
	}
}

func serveUserRequest(t *testing.T, handler http.Handler, method, path, accessToken, body string, wantStatus int) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("User-Agent", "user-http-test")
	if accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+accessToken)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != wantStatus {
		t.Fatalf("%s %s returned %d, want %d: %s", method, path, response.Code, wantStatus, response.Body)
	}
	return response
}
