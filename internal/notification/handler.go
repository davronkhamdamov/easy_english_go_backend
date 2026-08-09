package notification

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// Handler handles HTTP requests for notification management and queue task querying.
type Handler struct {
	service Service
	queue   *QueueWorker
}

// NewHandler initializes a new HTTP Handler instance.
func NewHandler(service Service, queue *QueueWorker) *Handler {
	return &Handler{
		service: service,
		queue:   queue,
	}
}

// RegisterRoutes registers HTTP endpoints with a standard net/http ServeMux or router.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/notifications", h.HandleListAllNotifications)
	mux.HandleFunc("POST /api/v1/notifications/email", h.HandleSendEmail)
	mux.HandleFunc("POST /api/v1/notifications/push", h.HandleSendPush)
	mux.HandleFunc("POST /api/v1/notifications/devices", h.HandleRegisterDeviceToken)
	mux.HandleFunc("GET /api/v1/notifications/devices/{id}", h.HandleGetUserDeviceTokens)
	mux.HandleFunc("POST /api/v1/notifications", h.HandleCreateNotification)
	mux.HandleFunc("GET /api/v1/notifications/{id}", h.HandleGetNotificationOrUser)
	mux.HandleFunc("POST /api/v1/notifications/{id}/cancel", h.HandleCancelNotification)
	mux.HandleFunc("GET /api/v1/queue/tasks/{id}", h.HandleGetJobTask)
	mux.HandleFunc("GET /api/v1/queue/stats", h.HandleGetQueueStats)
	mux.HandleFunc("POST /api/v1/queue/dlq/retry", h.HandleRetryDLQTask)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// HandleSendEmail handles POST requests to queue email notifications.
func (h *Handler) HandleSendEmail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req SendEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	notif, task, err := h.service.EnqueueEmail(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"message":      "email notification queued successfully",
		"notification": notif,
		"task":         task,
	})
}

// HandleSendPush handles POST requests to queue push notifications.
func (h *Handler) HandleSendPush(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req SendPushRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	notif, task, err := h.service.EnqueuePush(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"message":      "push notification queued successfully",
		"notification": notif,
		"task":         task,
	})
}

// HandleRegisterDeviceToken handles POST /api/v1/notifications/devices.
func (h *Handler) HandleRegisterDeviceToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req RegisterDeviceTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if err := h.service.RegisterDeviceToken(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "device token registered successfully",
	})
}

// HandleGetUserDeviceTokens handles GET /api/v1/notifications/devices/{userID}.
func (h *Handler) HandleGetUserDeviceTokens(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	userID := r.PathValue("id")
	if userID == "" {
		userID = strings.TrimPrefix(r.URL.Path, "/api/v1/notifications/devices/")
	}
	userID = strings.TrimSpace(userID)

	if userID == "" {
		writeError(w, http.StatusBadRequest, "user ID is required")
		return
	}

	tokens, err := h.service.GetUserDeviceTokens(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": userID,
		"devices": tokens,
		"count":   len(tokens),
	})
}


// HandleCreateNotification handles generic notification enqueue requests.
func (h *Handler) HandleCreateNotification(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req CreateNotificationRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	notif, task, err := h.service.EnqueueNotification(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"message":      "notification queued successfully",
		"notification": notif,
		"task":         task,
	})
}

// HandleGetNotificationOrUser handles GET /api/v1/notifications/{id} or /api/v1/notifications/user/{userID}.
func (h *Handler) HandleGetNotificationOrUser(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/notifications/")

	if strings.HasPrefix(path, "user/") {
		userID := strings.TrimPrefix(path, "user/")
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

		if limit <= 0 {
			limit = 20
		}

		notifs, err := h.service.ListUserNotifications(r.Context(), userID, limit, offset)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user_id":       userID,
			"notifications": notifs,
			"count":         len(notifs),
		})
		return
	}

	id := path
	if id == "" {
		writeError(w, http.StatusBadRequest, "notification ID is required")
		return
	}

	notif, err := h.service.GetNotification(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "notification not found")
		return
	}

	writeJSON(w, http.StatusOK, notif)
}

// HandleCancelNotification handles POST /api/v1/notifications/{id}/cancel.
func (h *Handler) HandleCancelNotification(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/notifications/")
	id := strings.TrimSuffix(path, "/cancel")

	if id == "" {
		writeError(w, http.StatusBadRequest, "notification ID is required")
		return
	}

	if err := h.service.CancelNotification(r.Context(), id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "notification cancelled successfully",
		"id":      id,
	})
}

// HandleGetJobTask handles GET /api/v1/queue/tasks/{id}.
func (h *Handler) HandleGetJobTask(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/v1/queue/tasks/")
	if id == "" {
		writeError(w, http.StatusBadRequest, "task ID is required")
		return
	}

	task, err := h.service.GetJobTask(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "job task not found")
		return
	}

	writeJSON(w, http.StatusOK, task)
}

// HandleGetQueueStats handles GET /api/v1/queue/stats.
func (h *Handler) HandleGetQueueStats(w http.ResponseWriter, r *http.Request) {
	if h.queue == nil {
		writeError(w, http.StatusServiceUnavailable, "queue worker not initialized")
		return
	}

	active, scheduled, dlq, err := h.queue.GetQueueStats(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"active_queue_len":    active,
		"scheduled_queue_len": scheduled,
		"dlq_len":             dlq,
	})
}

// HandleListAllNotifications handles GET /api/v1/notifications.
func (h *Handler) HandleListAllNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	notifs, err := h.service.ListAllNotifications(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"notifications": notifs,
		"count":         len(notifs),
	})
}

// HandleRetryDLQTask handles POST /api/v1/queue/dlq/retry.
func (h *Handler) HandleRetryDLQTask(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	var req struct {
		TaskID string `json:"task_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TaskID == "" {
		writeError(w, http.StatusBadRequest, "task_id is required")
		return
	}

	notif, err := h.service.RetryDLQTask(r.Context(), req.TaskID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"message":      "DLQ task replayed successfully",
		"notification": notif,
	})
}
