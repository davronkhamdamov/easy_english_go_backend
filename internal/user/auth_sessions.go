package user

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// UserSession represents an active user login session / refresh token binding.
type UserSession struct {
	ID           string    `json:"id"`
	UserID       string    `json:"user_id"`
	RefreshToken string    `json:"refresh_token"`
	UserAgent    string    `json:"user_agent,omitempty"`
	ClientIP     string    `json:"client_ip,omitempty"`
	IsRevoked    bool      `json:"is_revoked"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
}

// RefreshTokenRequest holds the refresh token for issuing a new access token.
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// AuthResponse represents the successful login/registration payload.
type AuthResponse struct {
	User               *UserResponse       `json:"user"`
	AccessToken        string              `json:"access_token"`
	RefreshToken       string              `json:"refresh_token"`
	TokenType          string              `json:"token_type"`
	ExpiresIn          int64               `json:"expires_in"` // Token lifetime in seconds
	TelegramMembership *TelegramMembership `json:"telegram_membership,omitempty"`
}

// JWTClaims defines standard and custom JWT claims structure.
type JWTClaims struct {
	UserID    string `json:"sub"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

type contextKey string

const UserIDContextKey contextKey = "user_id"

// RefreshTokenHandler renews the access token for an existing refresh session.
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

		if r.URL.Path != "/api/v1/user/account" {
			if profile, err := h.service.GetProfile(r.Context(), userID); err != nil || !profile.IsActive {
				respondError(w, http.StatusUnauthorized, "Account is unavailable")
				return
			}
		}
		ctx := context.WithValue(r.Context(), UserIDContextKey, userID)
		next(w, r.WithContext(ctx))
	}
}

// RefreshToken validates a refresh token and generates a fresh JWT access token.
func (s *UserServiceImpl) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	if refreshToken == "" {
		return nil, ErrInvalidToken
	}

	session, err := s.repo.GetSessionByRefreshToken(ctx, refreshToken)
	if err != nil {
		return nil, ErrSessionNotFound
	}

	if session.IsRevoked || time.Now().After(session.ExpiresAt) {
		return nil, ErrSessionNotFound
	}

	user, err := s.repo.GetByID(ctx, session.UserID)
	if err != nil {
		return nil, ErrUserNotFound
	}

	if !user.IsActive {
		return nil, errors.New("user account is deactivated")
	}

	// Generate new access token
	accessToken, err := s.GenerateJWT(user)
	if err != nil {
		return nil, err
	}

	return &AuthResponse{
		User:         user.ToResponse(),
		AccessToken:  accessToken,
		RefreshToken: session.RefreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.config.AccessTokenDuration.Seconds()),
	}, nil
}

// Logout revokes the given session refresh token.
func (s *UserServiceImpl) Logout(ctx context.Context, refreshToken string) error {
	session, err := s.repo.GetSessionByRefreshToken(ctx, refreshToken)
	if err != nil {
		return nil // idempotent logout
	}
	return s.repo.RevokeSession(ctx, session.ID)
}

// GenerateJWT creates a signed HS256 JWT access token for a user.
func (s *UserServiceImpl) GenerateJWT(u *User) (string, error) {
	now := time.Now().UTC()
	claims := JWTClaims{
		UserID:    u.ID,
		Email:     u.Email,
		Role:      u.Role,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(s.config.AccessTokenDuration).Unix(),
	}

	headerJSON, _ := json.Marshal(map[string]string{
		"alg": "HS256",
		"typ": "JWT",
	})
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	unsignedToken := headerB64 + "." + claimsB64

	h := hmac.New(sha256.New, s.config.JWTSecret)
	h.Write([]byte(unsignedToken))
	signature := base64.RawURLEncoding.EncodeToString(h.Sum(nil))

	return unsignedToken + "." + signature, nil
}

// ValidateToken parses and verifies an HS256 JWT string, returning the User ID.
func (s *UserServiceImpl) ValidateToken(tokenString string) (string, error) {
	parts := strings.Split(tokenString, ".")
	if len(parts) != 3 {
		return "", ErrInvalidToken
	}

	unsignedToken := parts[0] + "." + parts[1]
	h := hmac.New(sha256.New, s.config.JWTSecret)
	h.Write([]byte(unsignedToken))
	expectedSignature := base64.RawURLEncoding.EncodeToString(h.Sum(nil))

	if !hmac.Equal([]byte(parts[2]), []byte(expectedSignature)) {
		return "", ErrInvalidToken
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalidToken
	}

	var claims JWTClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return "", ErrInvalidToken
	}

	if claims.UserID == "" || time.Now().Unix() >= claims.ExpiresAt {
		return "", ErrInvalidToken
	}

	return claims.UserID, nil
}

func (s *UserServiceImpl) createAuthResponse(ctx context.Context, u *User, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error) {
	accessToken, err := s.GenerateJWT(u)
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshTokenBytes := make([]byte, 32)
	_, _ = rand.Read(refreshTokenBytes)
	refreshToken := hex.EncodeToString(refreshTokenBytes)

	now := time.Now().UTC()
	session := &UserSession{
		ID:           generateUUID(),
		UserID:       u.ID,
		RefreshToken: refreshToken,
		UserAgent:    userAgent,
		ClientIP:     clientIP,
		IsRevoked:    false,
		ExpiresAt:    now.Add(s.config.RefreshTokenDuration),
		CreatedAt:    now,
	}

	if err := s.repo.CreateSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to create user session: %w", err)
	}

	if len(deviceToken) > 0 && deviceToken[0] != "" {
		_ = s.RegisterDeviceToken(ctx, u.ID, deviceToken[0], "android")
	}

	return &AuthResponse{
		User:         u.ToResponse(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.config.AccessTokenDuration.Seconds()),
	}, nil
}

// generateUUID produces a random 36-character UUID v4 string.
func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (h *UserHandler) adminOnly(next http.HandlerFunc) http.HandlerFunc {
	return h.AuthMiddleware(func(w http.ResponseWriter, r *http.Request) {
		id, _ := r.Context().Value(UserIDContextKey).(string)
		profile, err := h.service.GetProfile(r.Context(), id)
		if err != nil || profile.Role != "admin" {
			respondError(w, http.StatusForbidden, "Admin access required")
			return
		}
		next(w, r)
	})
}
