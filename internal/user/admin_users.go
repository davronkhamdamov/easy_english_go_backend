package user

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// AdminCreateUserRequest holds fields for admin user creation.
type AdminCreateUserRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password,omitempty"`
	FullName  string `json:"full_name"`
	Role      string `json:"role"`
	Status    string `json:"status"`
	AvatarURL string `json:"avatar_url,omitempty"`
}

// AdminUpdateUserRequest holds fields for admin user updates.
type AdminUpdateUserRequest struct {
	Email     string `json:"email,omitempty"`
	FullName  string `json:"full_name,omitempty"`
	Role      string `json:"role,omitempty"`
	Status    string `json:"status,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	IsActive  *bool  `json:"is_active,omitempty"`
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

// ListUsers returns all users matching optional search, role, and status query filters.
func (s *UserServiceImpl) ListUsers(ctx context.Context, search, role, status string) ([]*UserResponse, error) {
	users, err := s.repo.List(ctx, search, role, status)
	if err != nil {
		return nil, err
	}
	res := make([]*UserResponse, 0, len(users))
	for _, u := range users {
		resp := u.ToResponse()
		if s.notifService != nil {
			tokens, err := s.notifService.GetUserDeviceTokens(ctx, u.ID)
			if err == nil && len(tokens) > 0 {
				dtList := make([]string, 0, len(tokens))
				for _, t := range tokens {
					if t.DeviceToken != "" {
						dtList = append(dtList, t.DeviceToken)
					}
				}
				resp.DeviceTokens = dtList
				resp.DeviceTokenCount = len(dtList)
			}
		}
		res = append(res, resp)
	}
	return res, nil
}

// AdminCreateUser creates a new user account with specified role and band scores.
func (s *UserServiceImpl) AdminCreateUser(ctx context.Context, req AdminCreateUserRequest) (*UserResponse, error) {
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	req.FullName = strings.TrimSpace(req.FullName)

	if req.Email == "" || req.FullName == "" {
		return nil, errors.New("email and full_name are required")
	}

	if _, err := s.repo.GetByEmail(ctx, req.Email); err == nil {
		return nil, ErrEmailAlreadyExists
	}

	password := req.Password
	if password == "" {
		password = "password123"
	}
	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	now := time.Now().UTC()
	role := req.Role
	if role == "" {
		role = "student"
	}
	status := req.Status
	if status == "" {
		status = "active"
	}

	newUser := &User{
		ID:           fmt.Sprintf("usr_%s_%d", role, time.Now().UnixNano()%10000),
		Email:        req.Email,
		PasswordHash: string(hashedBytes),
		FullName:     req.FullName,
		AvatarURL:    req.AvatarURL,
		Role:         role,
		Status:       status,
		IsActive:     status != "suspended",
		CreatedAt:    now,
		UpdatedAt:    now,
		LastLoginAt:  now,
	}

	if err := s.repo.Create(ctx, newUser); err != nil {
		return nil, err
	}

	return newUser.ToResponse(), nil
}

// AdminUpdateUser updates user role, status, name, email, or profile metadata.
func (s *UserServiceImpl) AdminUpdateUser(ctx context.Context, id string, req AdminUpdateUserRequest) (*UserResponse, error) {
	u, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, ErrUserNotFound
	}

	if req.FullName != "" {
		u.FullName = req.FullName
	}
	if req.Email != "" {
		u.Email = req.Email
	}
	if req.Role != "" {
		u.Role = req.Role
	}
	if req.Status != "" {
		u.Status = req.Status
		u.IsActive = req.Status != "suspended"
	}
	if req.IsActive != nil {
		u.IsActive = *req.IsActive
	}
	if req.AvatarURL != "" {
		u.AvatarURL = req.AvatarURL
	}

	if err := s.repo.Update(ctx, u); err != nil {
		return nil, err
	}

	return u.ToResponse(), nil
}

// AdminDeleteUser removes a user by ID.
func (s *UserServiceImpl) AdminDeleteUser(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}
