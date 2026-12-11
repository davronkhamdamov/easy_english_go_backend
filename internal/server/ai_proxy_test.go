package server

import (
	"easy/internal/user"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAIEvaluationRequiresAccountAndLimitsRequests(t *testing.T) {
	t.Setenv("AI_ENGINE_URL", "http://ai.test")
	t.Setenv("AI_ENGINE_SECRET", "service-key")
	originalTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = originalTransport })
	forwarded := 0
	http.DefaultTransport = practiceTransport(func(req *http.Request) (*http.Response, error) {
		forwarded++
		if req.URL.Host != "ai.test" || req.URL.Path != "/api/v1/ai/evaluate-writing" {
			t.Errorf("unexpected upstream URL: %s", req.URL)
		}
		if req.Header.Get("X-AI-Engine-Key") != "service-key" || req.Header.Get("Authorization") != "" {
			t.Error("gateway should forward only the configured service key to the engine")
		}
		response := httptest.NewRecorder()
		response.WriteHeader(http.StatusOK)
		return response.Result(), nil
	})

	config := DefaultConfig()
	router := NewRouter(config, nil)
	handler := router.SetupRoutes()
	account := &user.User{ID: "ai-learner", Email: "ai-learner@example.test", IsActive: true, Role: "student"}
	if err := router.userRepo.Create(t.Context(), account); err != nil {
		t.Fatal(err)
	}
	token, err := GenerateJWT(account.ID, account.Role, config.JWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, token, body string) int {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.RemoteAddr = "192.0.2.89:1000"
		req.Header.Set("X-AI-Engine-Key", "client-supplied-key")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response.Code
	}
	if status := post("/api/v1/ai/evaluate-writing", "", "{}"); status != http.StatusUnauthorized {
		t.Fatalf("guest evaluation status = %d, want 401", status)
	}
	if status := post("/api/v1/ai/evaluate-writing", token, strings.Repeat("x", 129<<10)); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized evaluation status = %d, want 413", status)
	}
	for range 3 {
		if status := post("/api/v1/writing/evaluate/", token, `{"essay":"practice"}`); status != http.StatusOK {
			t.Fatalf("legacy writing evaluation status = %d, want 200", status)
		}
	}
	if status := post("/api/v1/ai/evaluate-writing", token, "{}"); status != http.StatusTooManyRequests {
		t.Fatalf("account over limit status = %d, want 429", status)
	}
	if forwarded != 3 {
		t.Fatalf("forwarded %d requests, want 3", forwarded)
	}
}
