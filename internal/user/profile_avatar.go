package user

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	profileAvatarPath = "/api/v1/user/avatars/"
	maxAvatarSide     = 256
	maxAvatarBytes    = 300 << 10
	maxProfileBody    = 420 << 10
)

var (
	errInvalidAvatar = errors.New("choose a valid profile image")
	errInvalidName   = errors.New("enter a full name of 1 to 255 characters")
	errEmptyEdit     = errors.New("provide a full name or profile image")
)

type EditProfileRequest struct {
	FullName    *string `json:"full_name,omitempty"`
	AvatarImage []byte  `json:"avatar_image,omitempty"`
}

type ProfileAvatar struct {
	Key  string
	URL  string
	Data []byte
}

// EditProfileHandler updates the supplied profile fields in a single write.
// @Summary      Edit the current user's name and avatar
// @Tags         User Profile
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      EditProfileRequest  true  "Profile edit"
// @Success      200      {object}  UserResponse
// @Failure      400      {object}  map[string]string
// @Router       /api/v1/user/profile [patch]
func (h *UserHandler) EditProfileHandler(w http.ResponseWriter, r *http.Request) {
	userID, _ := r.Context().Value(UserIDContextKey).(string)
	if userID == "" {
		respondError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req EditProfileRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProfileBody))
	if err := decoder.Decode(&req); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		respondError(w, http.StatusBadRequest, "Invalid profile edit")
		return
	}

	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	origin := (&url.URL{Scheme: scheme, Host: r.Host}).String()
	profile, err := h.service.EditProfile(r.Context(), userID, req, origin)
	switch {
	case err == nil:
		respondJSON(w, http.StatusOK, profile)
	case errors.Is(err, ErrUserNotFound):
		respondError(w, http.StatusNotFound, "User not found")
	case errors.Is(err, errInvalidName), errors.Is(err, errInvalidAvatar), errors.Is(err, errEmptyEdit):
		respondError(w, http.StatusBadRequest, err.Error())
	default:
		respondError(w, http.StatusInternalServerError, "Could not save the profile")
	}
}

// GetProfileAvatarHandler serves the image linked from a user's profile.
func (h *UserHandler) GetProfileAvatarHandler(w http.ResponseWriter, r *http.Request) {
	key, err := uuid.Parse(r.PathValue("key"))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	data, err := h.service.GetProfileAvatar(r.Context(), key.String())
	if errors.Is(err, ErrUserNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Could not load the profile image", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(data)
}

func (s *UserServiceImpl) EditProfile(ctx context.Context, userID string, req EditProfileRequest, origin string) (*UserResponse, error) {
	if req.FullName == nil && req.AvatarImage == nil {
		return nil, errEmptyEdit
	}
	if req.FullName != nil {
		name := strings.TrimSpace(*req.FullName)
		if name == "" || utf8.RuneCountInString(name) > 255 || strings.ContainsRune(name, 0) {
			return nil, errInvalidName
		}
		req.FullName = &name
	}

	var avatar *ProfileAvatar
	if req.AvatarImage != nil {
		data, err := normalizeProfileAvatar(req.AvatarImage)
		if err != nil {
			return nil, err
		}
		key := uuid.NewString()
		avatar = &ProfileAvatar{Key: key, URL: origin + profileAvatarPath + key, Data: data}
	}

	user, err := s.repo.EditProfile(ctx, userID, req.FullName, avatar)
	if err != nil {
		return nil, err
	}
	return user.ToResponse(), nil
}

func (s *UserServiceImpl) GetProfileAvatar(ctx context.Context, key string) ([]byte, error) {
	return s.repo.GetProfileAvatar(ctx, key)
}

func normalizeProfileAvatar(data []byte) ([]byte, error) {
	if len(data) == 0 || len(data) > maxAvatarBytes {
		return nil, errInvalidAvatar
	}
	size, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || size.Width > maxAvatarSide || size.Height > maxAvatarSide {
		return nil, errInvalidAvatar
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errInvalidAvatar
	}

	var clean bytes.Buffer
	if err := png.Encode(&clean, image); err != nil {
		return nil, err
	}
	return clean.Bytes(), nil
}
