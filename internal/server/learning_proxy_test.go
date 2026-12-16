package server

import (
	"easy/internal/user"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLearningRoutesForwardToDjango(t *testing.T) {
	type forwardedRequest struct {
		Method, URI, Body, Host, RequestID, Authorization, UserID, Role, Roles, Secret, IdempotencyKey string
	}
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = practiceTransport(func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		var body []byte
		var err error
		if req.Body != nil {
			body, err = io.ReadAll(req.Body)
		}
		if err != nil {
			t.Errorf("read upstream request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Backend", "django")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(forwardedRequest{
			Method: req.Method, URI: req.URL.RequestURI(), Body: string(body), Host: req.Host,
			RequestID: req.Header.Get("X-Request-ID"), Authorization: req.Header.Get("Authorization"),
			UserID: req.Header.Get("X-User-ID"), Role: req.Header.Get("X-User-Role"), Roles: req.Header.Get("X-User-Roles"), Secret: req.Header.Get("X-Gateway-Secret"),
			IdempotencyKey: req.Header.Get("Idempotency-Key"),
		})
		return w.Result(), nil
	})
	t.Setenv("GATEWAY_SECRET", "api-test-secret")
	// The older environment name also supports current and older mobile routes.
	t.Setenv("DJANGO_BACKEND_URL", "")
	t.Setenv("DJANGO_SERVICE_URL", "http://django.test/ignored-prefix")
	cfg := DefaultConfig()
	router := NewRouter(cfg, nil)
	handler := router.SetupRoutes()
	if err := router.userRepo.Create(t.Context(), &user.User{ID: "learner", Email: "learner@example.test", IsActive: true, Role: "student"}); err != nil {
		t.Fatal(err)
	}
	if err := router.userRepo.Create(t.Context(), &user.User{ID: "reviewer", Email: "reviewer@example.test", IsActive: true, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	token, err := GenerateJWT("learner", "student", cfg.JWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := GenerateJWT("learner", "student", cfg.JWTSecret, -time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := GenerateJWT("reviewer", "admin", cfg.JWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	for index, tc := range []struct {
		method, uri, body, token, authError, idempotencyKey string
	}{
		{method: http.MethodGet, uri: "/api/v1/practice/content?module=reading"},
		{method: http.MethodGet, uri: "/api/v1/practice"},
		{method: http.MethodGet, uri: "/api/v1/practice/"},
		{method: http.MethodGet, uri: "/api/v1/practice-attempts/", token: token},
		{method: http.MethodGet, uri: "/api/v1/progress/overview/", token: token},
		{method: http.MethodGet, uri: "/api/v1/podcast/", token: token},
		{method: http.MethodGet, uri: "/api/v1/placement/questions/", token: token},
		{method: http.MethodPost, uri: "/api/v1/placement/submit/", token: token, body: `{"user_answers":{"q1_grammar":1}}`},
		{method: http.MethodGet, uri: "/api/v1/vocabulary/tests/"},
		{method: http.MethodGet, uri: "/api/v1/grammar/topics/present-perfect/grammar-breakdowns/", token: token},
		{method: http.MethodPost, uri: "/api/v1/grammar/admin/breakdowns/grammar_001/publish/", token: adminToken, body: `{"expected_version":2}`},
		{method: http.MethodPost, uri: "/api/v1/vocabulary/admin/test-categories/", token: token, body: `{"title":"Academic verbs"}`},
		{method: http.MethodGet, uri: "/api/v1/daily-quest/today", token: token},
		{method: http.MethodGet, uri: "/api/v1/daily_quest/today", token: token},
		{method: http.MethodPost, uri: "/api/v1/daily-quest/complete/", token: token, body: "{}"},
		{method: http.MethodPost, uri: "/api/v1/daily-quest/freeze/", token: token, body: "{}"},
		{method: http.MethodGet, uri: "/api/v1/mock_exam/papers", token: token},
		{method: http.MethodGet, uri: "/api/v1/mock-exam/daily-quest-2026-11-29", token: token},
		{method: http.MethodPost, uri: "/api/v1/mock-exam/submit/", token: token, body: `{"exam_paper_id":"daily-quest-2026-11-29","user_answers":{"q1":"my answer"}}`},
		{method: http.MethodPost, uri: "/api/v1/feedback/", token: token, idempotencyKey: "5fe6c325-7d3e-499a-8546-ca221b305d96", body: `{"category":"report","title":"Audio issue","message":"Playback stops early."}`},
		{method: http.MethodGet, uri: "/api/v1/feedback/admin/?category=report&status=new", token: adminToken},
		{method: http.MethodPatch, uri: "/api/v1/feedback/admin/5fe6c325-7d3e-499a-8546-ca221b305d96/", token: adminToken, body: `{"status":"resolved"}`},
		{method: http.MethodGet, uri: "/api/v1/practice/content", token: "bad-token", authError: "Unauthorized: invalid token formatting"},
		{method: http.MethodGet, uri: "/api/v1/mock-exam/papers", token: expired, authError: "Unauthorized: token has expired"},
	} {
		t.Run(tc.method+" "+tc.uri, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.uri, strings.NewReader(tc.body))
			req.RemoteAddr = fmt.Sprintf("198.51.100.%d:1000", index+1)
			req.Header.Set("X-User-ID", "unverified-user")
			req.Header.Set("X-Gateway-Secret", "forged")
			req.Header.Set("X-User-Role", "unverified-role")
			req.Header.Set("X-User-Roles", "unverified-roles")
			req.Header.Set("X-Request-ID", "learning-proxy-test")
			if tc.idempotencyKey != "" {
				req.Header.Set("Idempotency-Key", tc.idempotencyKey)
			}
			var authorization, user, role, secret string
			if tc.token != "" {
				authorization, user, role, secret = "Bearer "+tc.token, "learner", "student", "api-test-secret"
				req.Header.Set("Authorization", authorization)
			}
			if tc.token == adminToken {
				user, role = "reviewer", "admin"
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			if tc.authError != "" {
				var response map[string]string
				if rr.Code != http.StatusUnauthorized || rr.Header().Get("X-Backend") != "" {
					t.Fatalf("expected gateway 401, got %d: %s", rr.Code, rr.Body.String())
				}
				if err := json.NewDecoder(rr.Body).Decode(&response); err != nil || response["error"] != tc.authError {
					t.Fatalf("expected %q, got %v (decode error: %v)", tc.authError, response, err)
				}
				return
			}

			if rr.Code != http.StatusUnprocessableEntity || rr.Header().Get("X-Backend") != "django" {
				t.Fatalf("expected Django 422, got %d: %s", rr.Code, rr.Body.String())
			}
			var got forwardedRequest
			if err := json.NewDecoder(rr.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			want := forwardedRequest{
				Method: tc.method, URI: tc.uri, Body: tc.body, Host: "django.test",
				RequestID: "learning-proxy-test", Authorization: authorization, UserID: user, Role: role, Roles: role, Secret: secret,
				IdempotencyKey: tc.idempotencyKey,
			}
			if got != want {
				t.Errorf("forwarded request = %+v, want %+v", got, want)
			}
		})
	}
}

func TestLearningProxyUnreachableDjango(t *testing.T) {
	t.Setenv("DJANGO_BACKEND_URL", "http://127.0.0.1:0")
	handler := NewRouter(nil, nil).SetupRoutes()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/practice/content", nil)
	req.RemoteAddr = "192.0.2.22:1000"
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusBadGateway || rr.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("expected JSON 502, got %d: %s", rr.Code, rr.Body.String())
	}
	var response map[string]string
	if err := json.NewDecoder(rr.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response["error"] != "Upstream microservice engine unreachable" || response["detail"] == "" {
		t.Errorf("unexpected upstream error: %v", response)
	}
}
