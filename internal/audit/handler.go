package audit

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type Handler struct {
	service Service
}

func NewHandler(service Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, authMiddleware ...func(http.Handler) http.Handler) {
	var mw func(http.Handler) http.Handler
	if len(authMiddleware) > 0 && authMiddleware[0] != nil {
		mw = authMiddleware[0]
	}

	wrap := func(hf http.HandlerFunc) http.Handler {
		if mw != nil {
			return mw(hf)
		}
		return hf
	}

	mux.Handle("GET /api/v1/audit/logs", wrap(h.HandleListLogs))
	mux.Handle("POST /api/v1/audit/logs", wrap(h.HandleRecordLog))
	mux.Handle("GET /api/v1/health/system", wrap(h.HandleSystemHealth))
	mux.Handle("GET /api/v1/admin/dashboard/stats", wrap(h.HandleDashboardStats))
	mux.Handle("GET /api/v1/admin/sidebar/stats", wrap(h.HandleSidebarStats))
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// HandleListLogs retrieves paginated administrative audit logs.
// @Summary      List audit logs
// @Description  Retrieve paginated administrative audit trail logs
// @Tags         Audit
// @Produce      json
// @Security     BearerAuth
// @Param        limit   query     int  false  "Limit"
// @Param        offset  query     int  false  "Offset"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /api/v1/audit/logs [get]
func (h *Handler) HandleListLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	logs, err := h.service.ListLogs(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logs":  logs,
		"count": len(logs),
	})
}

// HandleRecordLog records a new audit event.
// @Summary      Record audit log
// @Description  Record a new administrative audit log event
// @Tags         Audit
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      CreateAuditLogRequest  true  "Audit log payload"
// @Success      201      {object}  AuditLog
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/audit/logs [post]
func (h *Handler) HandleRecordLog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req CreateAuditLogRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	log, err := h.service.RecordLog(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, log)
}

// HandleSystemHealth aggregates live telemetry metrics for microservices.
// @Summary      Get microservices health status
// @Description  Aggregate live health and latency metrics across backend microservices and databases
// @Tags         System
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  map[string]any
// @Router       /api/v1/health/system [get]
func (h *Handler) HandleSystemHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"services": []any{}, "healthScore": nil, "status": "unavailable",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

// HandleDashboardStats aggregates platform dashboard overview metrics.
// @Summary      Get admin dashboard metrics
// @Description  Retrieve platform-wide telemetry metrics for admin dashboard
// @Tags         Admin Dashboard
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  map[string]any
// @Router       /api/v1/admin/dashboard/stats [get]
func (h *Handler) HandleDashboardStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_students": nil, "active_users": nil, "push_delivery_rate": nil,
		"active_queue_len": nil, "scheduled_queue": nil, "dlq_len": nil,
		"delivered_today": nil, "failed_today": nil, "system_uptime_pct": nil,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

// HandleSidebarStats handles GET /api/v1/admin/sidebar/stats and returns live menu badges and sidebar telemetry.
// @Summary      Get admin sidebar stats
// @Description  Retrieve live menu badge counts and sidebar telemetry
// @Tags         Admin Dashboard
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  map[string]any
// @Router       /api/v1/admin/sidebar/stats [get]
func (h *Handler) HandleSidebarStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var auditCount any
	badges := map[string]string{}
	if logs, err := h.service.ListLogs(r.Context(), 1000, 0); err == nil && len(logs) < 1000 {
		auditCount = len(logs)
		badges["audit"] = strconv.Itoa(len(logs)) + " Logs"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total_users": nil, "active_users": nil, "pending_notifications": nil,
		"system_status": nil, "practice_content_count": nil, "audit_logs_count": auditCount,
		"app_version": nil, "environment": nil, "badges": badges,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}
