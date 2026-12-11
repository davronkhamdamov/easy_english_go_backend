package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Handler handles HTTP requests for notification management and queue task querying.
type Handler struct {
	authenticatedUserID func(context.Context) string
	service             Service
	queue               *QueueWorker
}

// NewHandler initializes a new HTTP Handler instance.
func NewHandler(service Service, queue *QueueWorker) *Handler {
	return &Handler{
		service: service,
		queue:   queue,
	}
}

// RegisterRoutes registers HTTP endpoints with a standard net/http ServeMux or router.
func (h *Handler) SetAuthenticatedUserID(resolve func(context.Context) string) {
	h.authenticatedUserID = resolve
}

func (h *Handler) RegisterRoutes(mux *http.ServeMux, authMiddleware ...func(http.Handler) http.Handler) {
	var mw func(http.Handler) http.Handler
	if len(authMiddleware) > 0 && authMiddleware[0] != nil {
		mw = authMiddleware[0]
	}

	owner := func(hf http.HandlerFunc) http.Handler {
		if mw != nil {
			return mw(hf)
		}
		return hf
	}

	admin := owner
	if len(authMiddleware) > 1 && authMiddleware[1] != nil {
		admin = func(hf http.HandlerFunc) http.Handler { return authMiddleware[1](hf) }
	}

	mux.Handle("GET /api/v1/notifications", admin(h.HandleListAllNotifications))
	mux.Handle("POST /api/v1/notifications/email", admin(h.HandleSendEmail))
	mux.Handle("POST /api/v1/notifications/push", admin(h.HandleSendPush))
	mux.Handle("POST /api/v1/notifications/devices", owner(h.HandleRegisterDeviceToken))
	mux.Handle("POST /api/v1/notifications/devices/unregister", owner(h.handleUnregisterDeviceToken))
	mux.Handle("GET /api/v1/notifications/devices/{id}", owner(h.HandleGetUserDeviceTokens))
	mux.Handle("POST /api/v1/notifications", admin(h.HandleCreateNotification))
	mux.Handle("GET /api/v1/notifications/user/{id}", owner(h.HandleGetNotificationOrUser))
	mux.Handle("GET /api/v1/notifications/{id}", admin(h.HandleGetNotificationOrUser))
	mux.Handle("POST /api/v1/notifications/{id}/cancel", admin(h.HandleCancelNotification))
	mux.Handle("GET /api/v1/queue/tasks/{id}", admin(h.HandleGetJobTask))
	mux.Handle("GET /api/v1/queue/stats", admin(h.HandleGetQueueStats))
	mux.Handle("POST /api/v1/queue/dlq/retry", admin(h.HandleRetryDLQTask))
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
// @Summary      Send email notification
// @Description  Queue an email notification job into the Redis async pipeline
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      SendEmailRequest  true  "Email notification request"
// @Success      202      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/notifications/email [post]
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
		if errors.Is(err, ErrEmailUnavailable) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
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
// @Summary      Send push notification
// @Description  Queue an APNs or FCM push notification job. If user has no registered device tokens, the notification is ignored gracefully.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      SendPushRequest  true  "Push notification request"
// @Success      200      {object}  map[string]any
// @Success      202      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/notifications/push [post]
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

	if notif == nil && task == nil {
		msg := "push notification ignored: no registered device tokens found"
		if req.UserID != "" {
			msg = fmt.Sprintf("push notification ignored: no registered device tokens found for user %s", req.UserID)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"message":      msg,
			"status":       "ignored",
			"user_id":      req.UserID,
			"notification": nil,
			"task":         nil,
		})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"message":      "push notification queued successfully",
		"notification": notif,
		"task":         task,
	})
}

// HandleRegisterDeviceToken handles POST /api/v1/notifications/devices.
// @Summary      Register device notification token
// @Description  Register push notification device token for a given user
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      RegisterDeviceTokenRequest  true  "Device registration payload"
// @Success      200      {object}  map[string]string
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/notifications/devices [post]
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

	if h.authenticatedUserID != nil {
		req.UserID = h.authenticatedUserID(r.Context())
	}
	if err := h.service.RegisterDeviceToken(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"message": "device token registered successfully",
	})
}

func (h *Handler) handleUnregisterDeviceToken(w http.ResponseWriter, r *http.Request) {
	if h.authenticatedUserID == nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var request RegisterDeviceTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || strings.TrimSpace(request.DeviceToken) == "" {
		writeError(w, http.StatusBadRequest, "device_token is required")
		return
	}
	if err := h.service.RemoveDeviceToken(r.Context(), h.authenticatedUserID(r.Context()), request.DeviceToken); err != nil {
		writeError(w, http.StatusServiceUnavailable, "device could not be unregistered")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleGetUserDeviceTokens handles GET /api/v1/notifications/devices/{id}.
// @Summary      Get user device tokens
// @Description  Retrieve active push notification device tokens for user ID
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "User ID"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /api/v1/notifications/devices/{id} [get]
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
// @Summary      Create notification
// @Description  Create and enqueue a new notification
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      CreateNotificationRequest  true  "Create notification payload"
// @Success      202      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/notifications [post]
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
		if errors.Is(err, ErrEmailUnavailable) {
			writeError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if notif == nil && task == nil {
		msg := "notification ignored: no registered device tokens found"
		if req.UserID != "" {
			msg = fmt.Sprintf("notification ignored: no registered device tokens found for user %s", req.UserID)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"message":      msg,
			"status":       "ignored",
			"user_id":      req.UserID,
			"notification": nil,
			"task":         nil,
		})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"message":      "notification queued successfully",
		"notification": notif,
		"task":         task,
	})
}

// HandleGetNotificationOrUser handles GET /api/v1/notifications/{id} or /api/v1/notifications/user/{userID}.
// @Summary      Get notification details
// @Description  Retrieve notification record by ID or list notifications for user
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        id     path      string  true   "Notification ID or user/{userID}"
// @Param        limit  query     int     false  "Limit pagination"
// @Param        offset query     int     false  "Offset pagination"
// @Success      200    {object}  Notification
// @Failure      400    {object}  map[string]string
// @Failure      404    {object}  map[string]string
// @Router       /api/v1/notifications/{id} [get]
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
		for i, notification := range notifs {
			safe := *notification
			safe.Recipient = ""
			var push PushPayload
			if safe.Type == TypePush && json.Unmarshal(safe.Payload, &push) == nil {
				safe.Payload, _ = json.Marshal(push.Data)
			} else {
				safe.Payload = nil
			}
			notifs[i] = &safe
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
// @Summary      Cancel notification
// @Description  Cancel pending notification by ID
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Notification ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Router       /api/v1/notifications/{id}/cancel [post]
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
// @Summary      Get queue job task
// @Description  Inspect background job task execution details by ID
// @Tags         Queue
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "Task ID"
// @Success      200  {object}  JobTask
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/queue/tasks/{id} [get]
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
// @Summary      Get queue telemetry statistics
// @Description  Retrieve current active, scheduled, and dead-letter queue metrics
// @Tags         Queue
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  map[string]string
// @Failure      533  {object}  map[string]string
// @Router       /api/v1/queue/stats [get]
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
// @Summary      List all notifications
// @Description  Retrieve paginated list of all system notifications
// @Tags         Notifications
// @Produce      json
// @Security     BearerAuth
// @Param        limit   query     int  false  "Limit"
// @Param        offset  query     int  false  "Offset"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /api/v1/notifications [get]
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
// @Summary      Retry Dead Letter Queue (DLQ) task
// @Description  Replay a failed job task from Dead Letter Queue
// @Tags         Queue
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      map[string]string  true  "Task ID payload (task_id)"
// @Success      200      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/queue/dlq/retry [post]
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
