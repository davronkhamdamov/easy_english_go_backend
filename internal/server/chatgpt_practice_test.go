package server

import (
	"easy/internal/user"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type practiceTransport func(*http.Request) (*http.Response, error)

func (f practiceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestChatGPTPracticeProxy(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{"POST", "/api/v1/chatgpt-practice/sessions/"},
		{"GET", "/api/v1/telegram-membership/"},
		{"POST", "/api/v1/telegram-membership/"},
		{"GET", "/api/v1/chatgpt-practice/sessions/session-id/"},
		{"POST", "/api/v1/chatgpt-practice/sessions/session-id/report/"},
		{"GET", "/api/v1/sentence-builder/prompt/"},
		{"POST", "/api/v1/sentence-builder/free-check/"},
		{"POST", "/api/v1/chatgpt-practice/sentence-builder/sessions/"},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			originalTransport := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = originalTransport })
			http.DefaultTransport = practiceTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != tc.method || r.URL.Path != tc.path {
					t.Errorf("unexpected forwarded request: %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("X-User-ID") != "practice-user" {
					t.Errorf("missing verified user identity")
				}
				body, _ := io.ReadAll(r.Body)
				if string(body) != "{}" {
					t.Errorf("body was changed: %s", body)
				}
				return &http.Response{StatusCode: http.StatusAccepted, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})
			t.Setenv("DJANGO_BACKEND_URL", "http://django.test")
			cfg := DefaultConfig()
			router := NewRouter(cfg, nil)
			handler := router.SetupRoutes()
			seedPracticeUser(t, router)
			token, err := GenerateJWT("practice-user", "student", cfg.JWTSecret, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("X-User-ID", "forged")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusAccepted {
				t.Fatalf("expected 202 from upstream, got %d", rr.Code)
			}
		})
	}
}

func TestChatGPTOAuthProxyTrust(t *testing.T) {
	const approvalPath = "/api/v1/chatgpt-practice/oauth/approve/"
	for _, tc := range []struct {
		method, path, wantSecret string
		authenticated            bool
	}{
		{"GET", "/.well-known/oauth-authorization-server", "", false},
		{"POST", approvalPath, "", false},
		{"POST", approvalPath, "trusted-gateway-secret", true},
		{"POST", "/api/v1/chatgpt-practice/oauth/token/", "", true},
	} {
		t.Run(tc.method+tc.path+tc.wantSecret, func(t *testing.T) {
			originalTransport := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = originalTransport })
			http.DefaultTransport = practiceTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != tc.path || r.Header.Get("X-Easy-English-OAuth-Gateway") != tc.wantSecret {
					t.Errorf("unexpected forwarded path or OAuth trust header")
				}
				return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: http.NoBody}, nil
			})
			t.Setenv("DJANGO_BACKEND_URL", "http://django.test")
			t.Setenv("EASY_ENGLISH_OAUTH_GATEWAY_SECRET", "trusted-gateway-secret")
			cfg := DefaultConfig()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set("X-Easy-English-OAuth-Gateway", "forged")
			if tc.authenticated {
				token, err := GenerateJWT("practice-user", "student", cfg.JWTSecret, time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Authorization", "Bearer "+token)
			}
			rr := httptest.NewRecorder()
			router := NewRouter(cfg, nil)
			handler := router.SetupRoutes()
			seedPracticeUser(t, router)
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusNoContent {
				t.Fatalf("expected 204 from upstream, got %d", rr.Code)
			}
		})
	}
}

func seedPracticeUser(t *testing.T, router *Router) {
	t.Helper()
	if err := router.userRepo.Create(t.Context(), &user.User{ID: "practice-user", Email: "practice@example.test", Role: "student", IsActive: true}); err != nil {
		t.Fatal(err)
	}
}
