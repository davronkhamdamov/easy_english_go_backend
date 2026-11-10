package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type contextKey string

const UserIDContextKey contextKey = "user_id"

// UserHandler handles HTTP requests for user management and authentication.
type UserHandler struct {
	service UserService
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
	mux.HandleFunc("GET /api/v1/users", h.AuthMiddleware(h.GetUsersHandler))
	mux.HandleFunc("POST /api/v1/admin/users", h.AuthMiddleware(h.AdminCreateUserHandler))
	mux.HandleFunc("POST /api/v1/users", h.AuthMiddleware(h.AdminCreateUserHandler))
	mux.HandleFunc("PUT /api/v1/admin/users/{id}", h.AuthMiddleware(h.AdminUpdateUserHandler))
	mux.HandleFunc("PUT /api/v1/users/{id}", h.AuthMiddleware(h.AdminUpdateUserHandler))
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}", h.AuthMiddleware(h.AdminDeleteUserHandler))
	mux.HandleFunc("DELETE /api/v1/users/{id}", h.AuthMiddleware(h.AdminDeleteUserHandler))
	mux.HandleFunc("POST /api/v1/users/device-token", h.AuthMiddleware(h.RegisterDeviceTokenHandler))

	// Protected routes
	mux.HandleFunc("GET /api/v1/users/me", h.AuthMiddleware(h.GetProfileHandler))
	mux.HandleFunc("POST /api/v1/users/me", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("POST /api/v1/users/profile", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("GET /api/v1/user/profile", h.AuthMiddleware(h.GetProfileHandler))
	mux.HandleFunc("POST /api/v1/user/profile", h.AuthMiddleware(h.CreateProfileHandler))
	mux.HandleFunc("PUT /api/v1/user/profile", h.AuthMiddleware(h.UpdateProfileHandler))
	mux.HandleFunc("PUT /api/v1/users/me", h.AuthMiddleware(h.UpdateProfileHandler))
	mux.HandleFunc("DELETE /api/v1/user/account", h.AuthMiddleware(h.DeleteAccountHandler))
}

// RegisterHandler handles user registration requests.
// @Summary      Register a new user
// @Description  Create a new user account with email, password, and full name
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      RegisterRequest  true  "Registration payload"
// @Success      201      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  map[string]string
// @Router       /api/v1/auth/register [post]
func (h *UserHandler) RegisterHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	res, err := h.service.Register(r.Context(), req)
	if err != nil {
		if errors.Is(err, ErrEmailAlreadyExists) {
			respondError(w, http.StatusConflict, err.Error())
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, res)
}

// LoginHandler handles user authentication requests.
// @Summary      Login user
// @Description  Authenticate user with email and password, returning JWT tokens
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      LoginRequest  true  "Login credentials"
// @Success      200      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/auth/login [post]
func (h *UserHandler) LoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	userAgent := r.UserAgent()
	clientIP := getClientIP(r)

	res, err := h.service.Login(r.Context(), req, userAgent, clientIP)
	if err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			respondError(w, http.StatusUnauthorized, "Invalid email or password")
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, res)
}

type GoogleAuthRequest struct {
	IDToken     string `json:"id_token"`
	DeviceToken string `json:"device_token,omitempty"`
	FCMToken    string `json:"fcm_token,omitempty"`
}

// GoogleAuthHandler handles Firebase & Google OAuth authentication requests.
// @Summary      Google OAuth login
// @Description  Authenticate or register user using Google/Firebase ID token
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      GoogleAuthRequest  true  "Google ID Token payload"
// @Success      200      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/auth/google [post]
func (h *UserHandler) GoogleAuthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req GoogleAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.IDToken == "" {
		respondError(w, http.StatusBadRequest, "id_token parameter is required")
		return
	}

	userAgent := r.UserAgent()
	clientIP := getClientIP(r)

	dt := req.DeviceToken
	if dt == "" {
		dt = req.FCMToken
	}

	res, err := h.service.GoogleLogin(r.Context(), req.IDToken, userAgent, clientIP, dt)
	if err != nil {
		respondError(w, http.StatusUnauthorized, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, res)
}

// RefreshTokenHandler handles refresh token rotation and access token renewal.
// @Summary      Refresh access token
// @Description  Generate a new access token using a valid refresh token
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      RefreshTokenRequest  true  "Refresh token payload"
// @Success      200      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/auth/refresh [post]
func (h *UserHandler) RefreshTokenHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req RefreshTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	res, err := h.service.RefreshToken(r.Context(), req.RefreshToken)
	if err != nil {
		respondError(w, http.StatusUnauthorized, "Invalid or expired refresh token")
		return
	}

	respondJSON(w, http.StatusOK, res)
}

// GetProfileHandler returns the profile of the currently authenticated user.
// @Summary      Get current user profile
// @Description  Retrieve profile details of the authenticated user
// @Tags         User Profile
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  UserResponse
// @Failure      401  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/users/me [get]
func (h *UserHandler) GetProfileHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := r.Context().Value(UserIDContextKey).(string)
	if !ok || userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	profile, err := h.service.GetProfile(r.Context(), userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			respondError(w, http.StatusNotFound, "User profile not found")
			return
		}
		respondError(w, http.StatusInternalServerError, "Internal server error")
		return
	}

	respondJSON(w, http.StatusOK, profile)
}

// CreateProfileHandler handles initial user profile creation/setup.
// @Summary      Create user profile
// @Description  Initialize user profile details
// @Tags         User Profile
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      CreateProfileRequest  true  "Profile payload"
// @Success      201      {object}  UserResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/users/me [post]
func (h *UserHandler) CreateProfileHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := r.Context().Value(UserIDContextKey).(string)
	if !ok || userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req CreateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	profile, err := h.service.CreateProfile(r.Context(), userID, req)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			respondError(w, http.StatusNotFound, "User not found")
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, profile)
}

// UpdateProfileHandler updates profile details for the authenticated user.
// @Summary      Update user profile
// @Description  Update current user's profile information
// @Tags         User Profile
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      UpdateProfileRequest  true  "Profile update payload"
// @Success      200      {object}  UserResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/users/me [put]
func (h *UserHandler) UpdateProfileHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := r.Context().Value(UserIDContextKey).(string)
	if !ok || userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req UpdateProfileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	updated, err := h.service.UpdateProfile(r.Context(), userID, req)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			respondError(w, http.StatusNotFound, "User not found")
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, updated)
}

// LogoutHandler revokes the active refresh token session.
// @Summary      Logout user
// @Description  Revoke refresh token and terminate active session
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      RefreshTokenRequest  false  "Refresh token to revoke"
// @Success      200      {object}  map[string]string
// @Router       /api/v1/auth/logout [post]
func (h *UserHandler) LogoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req RefreshTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err == nil && req.RefreshToken != "" {
		_ = h.service.Logout(r.Context(), req.RefreshToken)
	}

	respondJSON(w, http.StatusOK, map[string]string{"message": "Successfully logged out"})
}

// AuthMiddleware validates JWT Bearer tokens and extracts UserID into Context.
func (h *UserHandler) AuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" {
			respondError(w, http.StatusUnauthorized, "Authorization header required")
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			respondError(w, http.StatusUnauthorized, "Authorization header must be Bearer <token>")
			return
		}

		userID, err := h.service.ValidateToken(parts[1])
		if err != nil {
			respondError(w, http.StatusUnauthorized, "Invalid or expired access token")
			return
		}

		ctx := context.WithValue(r.Context(), UserIDContextKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// Response Helpers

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

// AdminLoginHandler authenticates admin accounts.
// @Summary      Admin login
// @Description  Authenticate administrative user credentials
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      LoginRequest  true  "Admin credentials"
// @Success      200      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/auth/admin/login [post]
func (h *UserHandler) AdminLoginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req LoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	res, err := h.service.AdminLogin(r.Context(), req, r.UserAgent(), getClientIP(r))
	if err != nil {
		respondError(w, http.StatusUnauthorized, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, res)
}

// GetUsersHandler handles GET /api/v1/users (returns list of users matching query filters).
// @Summary      List users
// @Description  Retrieve a list of users filtered by search keyword, role, or status
// @Tags         Users
// @Produce      json
// @Security     BearerAuth
// @Param        search  query     string  false  "Search term (name or email)"
// @Param        role    query     string  false  "User role filter"
// @Param        status  query     string  false  "User status filter"
// @Success      200     {object}  map[string]any
// @Failure      500     {object}  map[string]string
// @Router       /api/v1/users [get]
func (h *UserHandler) GetUsersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	search := r.URL.Query().Get("search")
	role := r.URL.Query().Get("role")
	status := r.URL.Query().Get("status")

	users, err := h.service.ListUsers(r.Context(), search, role, status)
	if err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"users": users,
		"count": len(users),
	})
}

// AdminCreateUserHandler handles POST /api/v1/admin/users and POST /api/v1/users.
// @Summary      Admin create user
// @Description  Provision a new user account with administrative privileges
// @Tags         Admin Users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      AdminCreateUserRequest  true  "User creation payload"
// @Success      201      {object}  UserResponse
// @Failure      400      {object}  map[string]string
// @Failure      409      {object}  map[string]string
// @Router       /api/v1/admin/users [post]
func (h *UserHandler) AdminCreateUserHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req AdminCreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	user, err := h.service.AdminCreateUser(r.Context(), req)
	if err != nil {
		if errors.Is(err, ErrEmailAlreadyExists) {
			respondError(w, http.StatusConflict, err.Error())
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusCreated, user)
}

// AdminUpdateUserHandler handles PUT /api/v1/admin/users/{id} and PUT /api/v1/users/{id}.
// @Summary      Admin update user
// @Description  Modify user profile, role, or status by user ID
// @Tags         Admin Users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id       path      string                  true  "User ID"
// @Param        request  body      AdminUpdateUserRequest  true  "User update payload"
// @Success      200      {object}  UserResponse
// @Failure      400      {object}  map[string]string
// @Failure      404      {object}  map[string]string
// @Router       /api/v1/admin/users/{id} [put]
func (h *UserHandler) AdminUpdateUserHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPatch {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		id = strings.TrimPrefix(r.URL.Path, "/api/v1/admin/users/")
		id = strings.TrimPrefix(id, "/api/v1/users/")
	}

	if id == "" {
		respondError(w, http.StatusBadRequest, "User ID required")
		return
	}

	var req AdminUpdateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "Invalid request body")
		return
	}

	updated, err := h.service.AdminUpdateUser(r.Context(), id, req)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			respondError(w, http.StatusNotFound, "User not found")
			return
		}
		respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, updated)
}

// AdminDeleteUserHandler handles DELETE /api/v1/admin/users/{id} and DELETE /api/v1/users/{id}.
// @Summary      Admin delete user
// @Description  Permanently delete a user account by ID
// @Tags         Admin Users
// @Produce      json
// @Security     BearerAuth
// @Param        id   path      string  true  "User ID"
// @Success      200  {object}  map[string]string
// @Failure      400  {object}  map[string]string
// @Failure      404  {object}  map[string]string
// @Router       /api/v1/admin/users/{id} [delete]
func (h *UserHandler) AdminDeleteUserHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		id = strings.TrimPrefix(r.URL.Path, "/api/v1/admin/users/")
		id = strings.TrimPrefix(id, "/api/v1/users/")
	}

	if id == "" {
		respondError(w, http.StatusBadRequest, "User ID required")
		return
	}

	if err := h.service.AdminDeleteUser(r.Context(), id); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			respondError(w, http.StatusNotFound, "User not found")
			return
		}
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"message": "User deleted successfully",
		"id":      id,
	})
}

type AppleAuthRequest struct {
	IdentityToken string `json:"identity_token"`
	FullName      string `json:"full_name,omitempty"`
	DeviceToken   string `json:"device_token,omitempty"`
	FCMToken      string `json:"fcm_token,omitempty"`
}

// AppleAuthHandler handles Sign in with Apple authentication requests.
// @Summary      Apple OAuth login
// @Description  Authenticate or register user using Sign in with Apple identity token
// @Tags         Auth
// @Accept       json
// @Produce      json
// @Param        request  body      AppleAuthRequest  true  "Apple identity token payload"
// @Success      200      {object}  AuthResponse
// @Failure      400      {object}  map[string]string
// @Failure      401      {object}  map[string]string
// @Router       /api/v1/auth/apple [post]
func (h *UserHandler) AppleAuthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	var req AppleAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.IdentityToken == "" {
		respondError(w, http.StatusBadRequest, "identity_token parameter is required")
		return
	}

	dt := req.DeviceToken
	if dt == "" {
		dt = req.FCMToken
	}

	res, err := h.service.AppleLogin(r.Context(), req.IdentityToken, req.FullName, r.UserAgent(), getClientIP(r), dt)
	if err != nil {
		respondError(w, http.StatusUnauthorized, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, res)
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

// DeleteAccountHandler handles authenticated user self-account deletion.
// @Summary      Delete user account
// @Description  Delete the current authenticated user's account
// @Tags         User Profile
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Router       /api/v1/user/account [delete]
func (h *UserHandler) DeleteAccountHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		respondError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	userID, ok := r.Context().Value(UserIDContextKey).(string)
	if !ok || userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	if err := h.service.AdminDeleteUser(r.Context(), userID); err != nil {
		respondError(w, http.StatusInternalServerError, err.Error())
		return
	}

	respondJSON(w, http.StatusOK, map[string]string{
		"message": "Account successfully deleted",
	})
}
