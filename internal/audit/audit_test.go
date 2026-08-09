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

	if res["system_status"] != "healthy" {
		t.Errorf("expected system_status 'healthy', got %v", res["system_status"])
	}

	badges, ok := res["badges"].(map[string]any)
	if !ok {
		t.Fatalf("expected badges map in response")
	}

	if badges["users"] != "6 Users" {
		t.Errorf("expected badge users '6 Users', got %v", badges["users"])
	}
}
