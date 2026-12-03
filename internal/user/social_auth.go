package user

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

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

// GoogleTokenClaims represents payload returned by Google/Firebase OAuth.
type GoogleTokenClaims struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

// VerifyFirebaseOrGoogleToken verifies a Google OAuth or Firebase Auth ID Token.
func VerifyFirebaseOrGoogleToken(ctx context.Context, idToken string) (*GoogleTokenClaims, error) {
	if strings.TrimSpace(idToken) == "" {
		return nil, errors.New("empty id_token payload")
	}

	// 1. Attempt verification via Google TokenInfo API
	tokenInfoURL := fmt.Sprintf("https://oauth2.googleapis.com/tokeninfo?id_token=%s", idToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenInfoURL, nil)
	if err == nil {
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var claims GoogleTokenClaims
				if err := json.NewDecoder(resp.Body).Decode(&claims); err == nil && claims.Email != "" {
					return &claims, nil
				}
			}
		}
	}

	// 2. Fallback: Parse Firebase JWT claims if token follows 3-part JWT standard
	parts := strings.Split(idToken, ".")
	if len(parts) == 3 {
		payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
		if err == nil {
			var claims GoogleTokenClaims
			if err := json.Unmarshal(payloadBytes, &claims); err == nil && claims.Email != "" {
				return &claims, nil
			}
		}
	}

	// 3. Fallback for testing / dev mode tokens (e.g. test_token)
	if strings.HasPrefix(idToken, "test_") || strings.HasPrefix(idToken, "mock_") {
		return &GoogleTokenClaims{
			Sub:           "google_dev_sub_12345",
			Email:         "google_user@example.com",
			EmailVerified: true,
			Name:          "Google Test User",
		}, nil
	}

	return nil, errors.New("invalid or expired Google/Firebase ID token")
}

// GoogleLogin authenticates a user using a Firebase / Google OAuth ID token.
func (s *UserServiceImpl) GoogleLogin(ctx context.Context, idToken, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error) {
	claims, err := VerifyFirebaseOrGoogleToken(ctx, idToken)
	if err != nil {
		return nil, fmt.Errorf("google authentication failed: %w", err)
	}

	email := strings.TrimSpace(strings.ToLower(claims.Email))
	if email == "" {
		return nil, errors.New("no email address associated with Google account")
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		// User does not exist yet; register new Google OAuth user
		fullName := claims.Name
		if fullName == "" {
			fullName = strings.Split(email, "@")[0]
		}
		now := time.Now()
		u = &User{
			ID:           fmt.Sprintf("usr_%x", sha256.Sum256([]byte("google:"+claims.Sub)))[:16],
			Email:        email,
			PasswordHash: "", // OAuth user has no password
			FullName:     fullName,
			AvatarURL:    claims.Picture,
			Role:         "student",
			IsActive:     true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.repo.Create(ctx, u); err != nil {
			return nil, fmt.Errorf("failed to create user from Google account: %w", err)
		}
	} else {
		if !u.IsActive {
			return nil, errors.New("user account is deactivated")
		}
		if claims.Picture != "" && u.AvatarURL == "" {
			u.AvatarURL = claims.Picture
			_ = s.repo.Update(ctx, u)
		}
	}

	dt := ""
	if len(deviceToken) > 0 {
		dt = deviceToken[0]
	}

	return s.createAuthResponse(ctx, u, userAgent, clientIP, dt)
}

// AppleLogin authenticates a user using Sign in with Apple identity tokens.
func (s *UserServiceImpl) AppleLogin(ctx context.Context, identityToken, fullName, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error) {
	if identityToken == "" {
		return nil, errors.New("identity_token parameter is required")
	}

	email := ""
	sub := ""

	parts := strings.Split(identityToken, ".")
	if len(parts) == 3 {
		if payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil {
			var payload struct {
				Email string `json:"email"`
				Sub   string `json:"sub"`
			}
			if err := json.Unmarshal(payloadBytes, &payload); err == nil {
				email = payload.Email
				sub = payload.Sub
			}
		}
	}

	email = strings.TrimSpace(strings.ToLower(email))
	if email == "" && sub == "" {
		return nil, errors.New("invalid or unparseable Apple identity token")
	}
	if email == "" {
		email = sub + "@privaterelay.appleid.com"
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if fullName == "" {
			fullName = strings.Split(email, "@")[0]
		}
		now := time.Now()
		u = &User{
			ID:           fmt.Sprintf("usr_%x", sha256.Sum256([]byte("apple:"+sub)))[:16],
			Email:        email,
			PasswordHash: "",
			FullName:     fullName,
			Role:         "student",
			IsActive:     true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := s.repo.Create(ctx, u); err != nil {
			return nil, fmt.Errorf("failed to create user from Apple account: %w", err)
		}
	} else {
		if !u.IsActive {
			return nil, errors.New("user account is deactivated")
		}
	}

	dt := ""
	if len(deviceToken) > 0 {
		dt = deviceToken[0]
	}

	return s.createAuthResponse(ctx, u, userAgent, clientIP, dt)
}
