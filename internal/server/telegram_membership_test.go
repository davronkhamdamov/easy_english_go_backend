package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTelegramWebhookProxy(t *testing.T) {
	const path = "/api/v1/telegram-membership/webhook/"
	const header = "X-Telegram-Bot-Api-Secret-Token"
	t.Setenv("DJANGO_BACKEND_URL", "http://django.test")
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	http.DefaultTransport = practiceTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || r.URL.Path != path || r.Header.Get(header) != "test-secret" {
			t.Errorf("unexpected forwarded webhook: %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: http.NoBody}, nil
	})

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("{}"))
	req.Header.Set(header, "test-secret")
	recorder := httptest.NewRecorder()
	NewRouter(DefaultConfig(), nil).SetupRoutes().ServeHTTP(recorder, req)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("expected 204 from upstream, got %d", recorder.Code)
	}
}
