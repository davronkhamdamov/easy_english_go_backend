package server

import (
	"easy/internal/user"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGatewayHealthAndPingEndpoints(t *testing.T) {
	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	handler := router.SetupRoutes()

	t.Run("GET /health", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/health", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp map[string]interface{}
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode health response: %v", err)
		}

		if resp["status"] != "healthy" {
			t.Errorf("expected status 'healthy', got %v", resp["status"])
		}
	})

	t.Run("GET /api/v1/ping", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/ping", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		if rr.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rr.Code)
		}

		var resp map[string]string
		if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
			t.Fatalf("failed to decode ping response: %v", err)
		}

		if resp["message"] != "pong" {
			t.Errorf("expected message 'pong', got %v", resp["message"])
		}
	})
}

func TestEducationalProxyRoutes_UnconfiguredUpstream(t *testing.T) {
	t.Setenv("DJANGO_BACKEND_URL", "")
	t.Setenv("DJANGO_SERVICE_URL", "")
	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	handler := router.SetupRoutes()

	educationalEndpoints := []string{
		"/api/v1/grammar/topics",
		"/api/v1/placement/submit",
		"/api/v1/mock_exam/papers",
		"/api/v1/recommendations",
		"/api/v1/practice/content",
	}

	for _, ep := range educationalEndpoints {
		t.Run("Proxy "+ep, func(t *testing.T) {
			req := httptest.NewRequest("GET", ep, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if rr.Code != http.StatusServiceUnavailable {
				t.Fatalf("expected status 503 for unconfigured upstream %s, got %d", ep, rr.Code)
			}

			var resp map[string]string
			if err := json.NewDecoder(rr.Body).Decode(&resp); err != nil {
				t.Fatalf("failed to decode 503 response: %v", err)
			}

			if resp["status"] != "service_unavailable" {
				t.Errorf("expected status 'service_unavailable', got %s", resp["status"])
			}
		})
	}
}

func TestEducationalProxyRoutes_ConfiguredUpstream(t *testing.T) {
	// Spin up a mock Django server
	var receivedUserID, receivedRole, receivedReqID string
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = practiceTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		receivedUserID = r.Header.Get("X-User-ID")
		receivedRole = r.Header.Get("X-User-Role")
		receivedReqID = r.Header.Get("X-Request-ID")

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success","source":"django"}`))
		return w.Result(), nil
	})
	t.Setenv("DJANGO_BACKEND_URL", "http://django.test")

	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	handler := router.SetupRoutes()

	if err := router.userRepo.Create(t.Context(), &user.User{ID: "usr_test_123", Email: "router@example.test", Role: "student", IsActive: true}); err != nil {
		t.Fatal(err)
	}

	// Generate valid JWT token for Go auth context test
	token, err := GenerateJWT("usr_test_123", "student", cfg.JWTSecret, 1*time.Hour)
	if err != nil {
		t.Fatalf("Failed to generate JWT: %v", err)
	}

	req := httptest.NewRequest("GET", "/api/v1/grammar/topics", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-User-ID", "malicious_user_id_override") // Should be stripped by Go proxy!
	req.Header.Set("X-Request-ID", "req_custom_id_100")

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("Expected 200 OK from proxied Django mock, got %d", rr.Code)
	}

	if receivedUserID != "usr_test_123" {
		t.Errorf("Expected forwarded X-User-ID 'usr_test_123', got '%s'", receivedUserID)
	}
	if receivedRole != "student" {
		t.Errorf("Expected forwarded X-User-Role 'student', got '%s'", receivedRole)
	}
	if receivedReqID != "req_custom_id_100" {
		t.Errorf("Expected forwarded X-Request-ID 'req_custom_id_100', got '%s'", receivedReqID)
	}
}
