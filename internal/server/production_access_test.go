package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"easy/internal/user"
)

func TestProductionRouteAuthorization(t *testing.T) {
	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	router.SetupRoutes()
	for _, account := range []*user.User{
		{ID: "learner-a", Email: "a@example.test", Role: "student", IsActive: true},
		{ID: "learner-b", Email: "b@example.test", Role: "student", IsActive: true},
		{ID: "admin-a", Email: "admin@example.test", Role: "admin", IsActive: true},
	} {
		if err := router.userRepo.Create(t.Context(), account); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		method, path, id, body string
		status                 int
	}{
		{"POST", "/api/v1/users/profile", "learner-a", `{"role":"admin"}`, 201},
		{"GET", "/api/v1/users", "learner-a", "", 403},
		{"POST", "/api/v1/admin/users", "learner-a", "{}", 403},
		{"PUT", "/api/v1/users/learner-b", "learner-a", "{}", 403},
		{"DELETE", "/api/v1/admin/users/learner-b", "learner-a", "", 403},
		{"GET", "/api/v1/users", "admin-a", "", 200},
		{"GET", "/api/v1/admin/dashboard/stats", "learner-a", "", 403},
		{"GET", "/api/v1/admin/dashboard/stats", "admin-a", "", 200},
		{"GET", "/api/v1/queue/stats", "learner-a", "", 403},
		{"POST", "/api/v1/notifications/email", "admin-a", `{"to":"a@example.test","subject":"Hello","body":"Hello"}`, 503},
		{"POST", "/api/v1/notifications/devices", "learner-a", `{"user_id":"learner-b","device_token":"device-a"}`, 200},
		{"GET", "/api/v1/notifications/devices/learner-b", "learner-a", "", 403},
		{"GET", "/api/v1/notifications/user/learner-b", "learner-a", "", 403},
		{"GET", "/api/v1/notifications/user/learner-a", "learner-a", "", 200},
	} {
		t.Run(tc.method+tc.path+"/"+tc.id, func(t *testing.T) {
			token, err := GenerateJWT(tc.id, "admin", cfg.JWTSecret, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set("Authorization", "Bearer "+token)
			resp := httptest.NewRecorder()
			router.Mux.ServeHTTP(resp, req)
			if resp.Code != tc.status {
				t.Fatalf("got %d, want %d: %s", resp.Code, tc.status, resp.Body.String())
			}
		})
	}
}

func TestPublicAccountDeletionPage(t *testing.T) {
	resp := httptest.NewRecorder()
	handleAccountDeletionRequests(resp, httptest.NewRequest(http.MethodGet, "/account-deletion", nil))
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), "mailto:support@easy-english.uz") {
		t.Fatal("the public page must offer a way to request deletion")
	}
}
