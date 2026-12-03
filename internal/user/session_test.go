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
	var loggedIn AuthResponse
	if err := json.NewDecoder(login.Body).Decode(&loggedIn); err != nil {
		t.Fatal(err)
	}
	if loggedIn.User.ID != registered.User.ID || loggedIn.RefreshToken == "" || loggedIn.RefreshToken == registered.RefreshToken ||
		loggedIn.FCMToken != "legacy-device" || loggedIn.DeviceToken != "legacy-device" {
		t.Fatalf("login returned unexpected identity, session, or device fields")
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
	queued, err := notifRepo.ListUserNotifications(ctx, loggedIn.User.ID, 10, 0)
	if err != nil || len(queued) != 1 {
		t.Fatalf("expected one queued push across login and refresh, got %d: %v", len(queued), err)
	}
	var push notification.PushPayload
	if err := json.Unmarshal(queued[0].Payload, &push); err != nil || push.DeviceToken != "legacy-device" || push.Data["event"] != "user_login" {
		t.Fatalf("unexpected login push payload: %+v, %v", push, err)
	}
	registeredDeviceLogin := serveUserRequest(t, mux, http.MethodPost, "/api/v1/auth/login", "",
		`{"email":"session@example.com","password":"password123"}`, http.StatusOK)
	var withoutDevice AuthResponse
	if err := json.NewDecoder(registeredDeviceLogin.Body).Decode(&withoutDevice); err != nil {
		t.Fatal(err)
	}
	if withoutDevice.DeviceToken != "legacy-device" || withoutDevice.FCMToken != "legacy-device" {
		t.Fatal("login without a device token did not return the registered device")
	}
	queued, err = notifRepo.ListUserNotifications(ctx, loggedIn.User.ID, 10, 0)
	if err != nil || len(queued) != 2 {
		t.Fatalf("expected a second push for the registered device, got %d: %v", len(queued), err)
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
