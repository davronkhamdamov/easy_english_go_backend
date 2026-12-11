package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"easy/internal/notification"
)

// UserRegisterDeviceTokenRequest holds payload for device token registration.
type UserRegisterDeviceTokenRequest struct {
	DeviceToken string `json:"device_token"`
	FCMToken    string `json:"fcm_token,omitempty"`
	Platform    string `json:"platform"`
}

// RegisterDeviceTokenHandler registers a FCM/APNs push notification token for the user.
// @Summary      Register device token
// @Description  Register push notification device token for authenticated user
// @Tags         User Profile
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      UserRegisterDeviceTokenRequest  true  "Device token payload"
// @Success      200      {object}  map[string]any
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/users/device-token [post]
func (h *UserHandler) RegisterDeviceTokenHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := r.Context().Value(UserIDContextKey).(string)
	if !ok || userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req UserRegisterDeviceTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	token := req.DeviceToken
	if token == "" {
		token = req.FCMToken
	}
	if token == "" {
		respondError(w, http.StatusBadRequest, "device_token or fcm_token is required")
		return
	}

	if err := h.service.RegisterDeviceToken(r.Context(), userID, token, req.Platform); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"message":      "Device token registered successfully",
		"user_id":      userID,
		"device_token": token,
		"fcm_token":    token,
		"platform":     req.Platform,
	})
}

// RegisterDeviceToken saves the user's device token for future push notifications.
func (s *UserServiceImpl) RegisterDeviceToken(ctx context.Context, userID, deviceToken, platform string) error {
	if userID == "" || deviceToken == "" {
		return errors.New("user_id and device_token are required")
	}
	if platform == "" {
		platform = "android"
	}
	if s.notifService != nil {
		return s.notifService.RegisterDeviceToken(ctx, notification.RegisterDeviceTokenRequest{
			UserID:      userID,
			DeviceToken: deviceToken,
			Platform:    platform,
		})
	}
	return nil
}
