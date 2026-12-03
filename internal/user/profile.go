package user

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// CreateProfileRequest holds fields for initial profile setup.
type CreateProfileRequest struct {
	FullName  string `json:"full_name"`
	Bio       string `json:"bio,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	Role      string `json:"role,omitempty"`
}

// UpdateProfileRequest holds fields allowed for profile updates.
type UpdateProfileRequest struct {
	FullName  string `json:"full_name"`
	Bio       string `json:"bio"`
	AvatarURL string `json:"avatar_url"`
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

// GetProfile retrieves public user information by User ID.
func (s *UserServiceImpl) GetProfile(ctx context.Context, userID string) (*UserResponse, error) {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return u.ToResponse(), nil
}

// CreateProfile sets up initial profile details for a user.
func (s *UserServiceImpl) CreateProfile(ctx context.Context, userID string, req CreateProfileRequest) (*UserResponse, error) {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if req.FullName != "" {
		u.FullName = strings.TrimSpace(req.FullName)
	}
	if req.Bio != "" {
		u.Bio = strings.TrimSpace(req.Bio)
	}
	if req.AvatarURL != "" {
		u.AvatarURL = strings.TrimSpace(req.AvatarURL)
	}
	if req.Role != "" {
		u.Role = strings.TrimSpace(req.Role)
	}

	if err := s.repo.Update(ctx, u); err != nil {
		return nil, err
	}

	return u.ToResponse(), nil
}

// UpdateProfile modifies editable user fields.
func (s *UserServiceImpl) UpdateProfile(ctx context.Context, userID string, req UpdateProfileRequest) (*UserResponse, error) {
	u, err := s.repo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	if req.FullName != "" {
		u.FullName = strings.TrimSpace(req.FullName)
	}
	u.Bio = strings.TrimSpace(req.Bio)
	u.AvatarURL = strings.TrimSpace(req.AvatarURL)

	if err := s.repo.Update(ctx, u); err != nil {
		return nil, err
	}

	return u.ToResponse(), nil
}
