package user

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// UserHandler handles HTTP requests for user management and authentication.
type UserHandler struct {
	service            UserService
	telegramMembership func(context.Context, string, string) *TelegramMembership
}

// NewUserHandler initializes a new UserHandler instance.
func NewUserHandler(service UserService) *UserHandler {
	return &UserHandler{service: service}
}

// RegisterRoutes registers all HTTP endpoints onto a standard http.ServeMux or router.
func (h *UserHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/register", h.RegisterHandler)
	mux.HandleFunc("POST /api/v1/auth/login", h.LoginHandler)
	mux.HandleFunc("POST /api/v1/auth/admin/login", h.AdminLoginHandler)
	mux.HandleFunc("POST /api/v1/auth/google", h.GoogleAuthHandler)
	mux.HandleFunc("POST /api/v1/auth/apple", h.AppleAuthHandler)
	mux.HandleFunc("POST /api/v1/auth/refresh", h.RefreshTokenHandler)
	mux.HandleFunc("POST /api/v1/auth/logout", h.LogoutHandler)

	// Protected user & admin management routes
	mux.HandleFunc("GET /api/v1/users", h.adminOnly(h.GetUsersHandler))
	mux.HandleFunc("POST /api/v1/admin/users", h.adminOnly(h.AdminCreateUserHandler))
	mux.HandleFunc("POST /api/v1/users", h.adminOnly(h.AdminCreateUserHandler))
	mux.HandleFunc("PUT /api/v1/admin/users/{id}", h.adminOnly(h.AdminUpdateUserHandler))
	mux.HandleFunc("PUT /api/v1/users/{id}", h.adminOnly(h.AdminUpdateUserHandler))
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}", h.adminOnly(h.AdminDeleteUserHandler))
	mux.HandleFunc("DELETE /api/v1/users/{id}", h.adminOnly(h.AdminDeleteUserHandler))
	mux.HandleFunc("POST /api/v1/users/device-token", h.AuthMiddleware(h.RegisterDeviceTokenHandler))

	// Protected routes
	mux.HandleFunc("GET /api/v1/users/me", h.AuthMiddleware(h.GetProfileHandler))
	mux.HandleFunc("POST /api/v1/users/me", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("POST /api/v1/users/profile", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("GET /api/v1/user/profile", h.AuthMiddleware(h.GetProfileHandler))
	mux.HandleFunc("POST /api/v1/user/profile", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("PUT /api/v1/user/profile", h.AuthMiddleware(h.UpdateProfileHandler))
	mux.HandleFunc("PATCH /api/v1/user/profile", h.AuthMiddleware(h.EditProfileHandler))
	mux.HandleFunc("GET /api/v1/user/avatars/{key}", h.GetProfileAvatarHandler)
	mux.HandleFunc("PUT /api/v1/users/me", h.AuthMiddleware(h.UpdateProfileHandler))
	mux.HandleFunc("DELETE /api/v1/user/account", h.AuthMiddleware(h.DeleteAccountHandler))
}

func respondJSON(w http.ResponseWriter, statusCode int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func respondError(w http.ResponseWriter, statusCode int, message string) {
	respondJSON(w, statusCode, map[string]string{"error": message})
}

func getClientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	if xreal := r.Header.Get("X-Real-IP"); xreal != "" {
		return strings.TrimSpace(xreal)
	}
	return r.RemoteAddr
}
