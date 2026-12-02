package server

import (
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
		{"GET", "/api/v1/chatgpt-practice/sessions/session-id/"},
		{"POST", "/api/v1/chatgpt-practice/sessions/session-id/report/"},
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
			handler := NewRouter(cfg, nil).SetupRoutes()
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
