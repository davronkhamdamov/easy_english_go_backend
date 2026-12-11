package audit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandleSidebarStats(t *testing.T) {
	repo := NewMemoryRepository()
	service := NewAuditService(repo)
	handler := NewHandler(service)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/sidebar/stats", nil)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to decode response JSON: %v", err)
	}

	if res["system_status"] != nil {
		t.Errorf("expected unavailable system_status, got %v", res["system_status"])
	}

	badges, ok := res["badges"].(map[string]any)
	if !ok {
		t.Fatalf("expected badges map in response")
	}

	if badges["audit"] != "2 Logs" {
		t.Errorf("expected the repository audit count, got %v", badges["audit"])
	}
}
