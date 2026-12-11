package user

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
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

	if h.telegramMembership != nil && res.User != nil {
		res.TelegramMembership = h.telegramMembership(r.Context(), res.User.ID, res.User.Role)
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

// GoogleTokenClaims contains the identity and validation fields for a Google or Firebase token.
type GoogleTokenClaims struct {
	Sub           string          `json:"sub"`
	Email         string          `json:"email"`
	EmailVerified json.RawMessage `json:"email_verified"`
	Name          string          `json:"name"`
	Picture       string          `json:"picture"`
	Issuer        string          `json:"iss"`
	Audience      string          `json:"aud"`
	ExpiresAt     int64           `json:"exp,string"`
}

var providerHTTPClient = &http.Client{Timeout: 5 * time.Second}

func VerifyFirebaseOrGoogleToken(ctx context.Context, idToken string) (*GoogleTokenClaims, error) {
	if len(idToken) > 16384 {
		return nil, ErrInvalidToken
	}
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var envelope struct {
		Issuer string `json:"iss"`
	}
	if json.Unmarshal(payload, &envelope) != nil {
		return nil, ErrInvalidToken
	}
	if strings.HasPrefix(envelope.Issuer, "https://securetoken.google.com/") {
		return verifyFirebase(ctx, parts, payload)
	}
	audience := os.Getenv("GOOGLE_OAUTH_CLIENT_ID")
	if audience == "" {
		return nil, ErrInvalidToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://oauth2.googleapis.com/tokeninfo?"+url.Values{"id_token": {idToken}}.Encode(), nil)
	if err != nil {
		return nil, ErrInvalidToken
	}
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, ErrInvalidToken
	}
	defer resp.Body.Close()
	var claims GoogleTokenClaims
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&claims) != nil ||
		claims.Audience != audience || (claims.Issuer != "https://accounts.google.com" && claims.Issuer != "accounts.google.com") ||
		claims.ExpiresAt <= time.Now().Unix() || claims.Sub == "" {
		return nil, ErrInvalidToken
	}
	claims.Issuer = "https://accounts.google.com"
	return &claims, nil
}

func verifyFirebase(ctx context.Context, parts []string, payload []byte) (*GoogleTokenClaims, error) {
	project := os.Getenv("FIREBASE_PROJECT_ID")
	var claims struct {
		GoogleTokenClaims
		Exp      int64 `json:"exp"`
		IssuedAt int64 `json:"iat"`
		AuthTime int64 `json:"auth_time"`
	}
	now := time.Now().Unix()
	if project == "" || json.Unmarshal(payload, &claims) != nil ||
		claims.Issuer != "https://securetoken.google.com/"+project || claims.Audience != project ||
		claims.Exp <= now || claims.IssuedAt <= 0 || claims.IssuedAt > now ||
		claims.AuthTime <= 0 || claims.AuthTime > now || claims.Sub == "" || len(claims.Sub) > 128 {
		return nil, ErrInvalidToken
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	encodedHeader, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(encodedHeader, &header) != nil || header.Algorithm != "RS256" || header.KeyID == "" {
		return nil, ErrInvalidToken
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.googleapis.com/robot/v1/metadata/x509/securetoken@system.gserviceaccount.com", nil)
	if err != nil {
		return nil, ErrInvalidToken
	}
	resp, err := providerHTTPClient.Do(req)
	if err != nil {
		return nil, ErrInvalidToken
	}
	defer resp.Body.Close()
	var keys map[string]string
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&keys) != nil {
		return nil, ErrInvalidToken
	}
	block, _ := pem.Decode([]byte(keys[header.KeyID]))
	if block == nil {
		return nil, ErrInvalidToken
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, ErrInvalidToken
	}
	publicKey, ok := cert.PublicKey.(*rsa.PublicKey)
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ok || err != nil || rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], signature) != nil {
		return nil, ErrInvalidToken
	}
	return &claims.GoogleTokenClaims, nil
}

func (s *UserServiceImpl) GoogleLogin(ctx context.Context, idToken, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error) {
	claims, err := VerifyFirebaseOrGoogleToken(ctx, idToken)
	if err != nil {
		return nil, ErrInvalidToken
	}
	// The legacy ID is bound to the provider subject, so existing social users can still sign in.
	firebaseLogin := strings.HasPrefix(claims.Issuer, "https://securetoken.google.com/")
	legacyID := fmt.Sprintf("usr_%x", sha256.Sum256([]byte("google:"+claims.Sub)))[:16]
	providerID := socialAccountID(claims.Issuer, claims.Audience, claims.Sub)
	u, err := s.repo.GetByID(ctx, providerID)
	if errors.Is(err, ErrUserNotFound) && firebaseLogin {
		u, err = s.repo.GetByID(ctx, legacyID)
	}
	if errors.Is(err, ErrUserNotFound) {
		email := strings.TrimSpace(strings.ToLower(claims.Email))
		if email == "" || (string(claims.EmailVerified) != "true" && string(claims.EmailVerified) != `"true"`) {
			return nil, errors.New("a verified email is required")
		}
		fullName := claims.Name
		if fullName == "" {
			fullName = strings.Split(email, "@")[0]
		}
		now := time.Now()
		u = &User{ID: providerID, Email: email, FullName: fullName, AvatarURL: claims.Picture,
			Role: "student", IsActive: true, CreatedAt: now, UpdatedAt: now}
		if firebaseLogin {
			u.FirebaseSubject = claims.Sub
		}
		if err := s.repo.Create(ctx, u); err != nil {
			return nil, errors.New("could not create the account")
		}
	} else if err != nil {
		return nil, ErrInvalidToken
	}
	if !u.IsActive || u.PasswordHash != "" || u.Role != "student" {
		return nil, ErrInvalidToken
	}
	if firebaseLogin && u.FirebaseSubject == "" {
		u.FirebaseSubject = claims.Sub
		if err := s.repo.Update(ctx, u); err != nil {
			return nil, ErrInvalidToken
		}
	}
	return s.createAuthResponse(ctx, u, userAgent, clientIP, deviceToken...)
}

// Apple login remains unavailable until the client and provider revocation flow ship.
func (s *UserServiceImpl) AppleLogin(ctx context.Context, identityToken, fullName, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error) {
	return nil, errors.New("Apple sign-in is unavailable")
}

func socialAccountID(issuer, audience, subject string) string {
	return fmt.Sprintf("usr_%x", sha256.Sum256([]byte(issuer+":"+audience+":"+subject)))[:36]
}
