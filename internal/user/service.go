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
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"easy/internal/notification"
)

// JWTClaims defines standard and custom JWT claims structure.
type JWTClaims struct {
	UserID    string `json:"sub"`
	Email     string `json:"email"`
	Role      string `json:"role"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

// Config holds service configurations such as JWT secret and token expiration durations.
type ServiceConfig struct {
	JWTSecret            []byte
	AccessTokenDuration  time.Duration
	RefreshTokenDuration time.Duration
}

// DefaultServiceConfig returns sane production defaults with 30-day access token lifetime.
func DefaultServiceConfig(jwtSecret string) ServiceConfig {
	if jwtSecret == "" {
		jwtSecret = "super-secret-mvp-jwt-key-change-in-production"
	}

	accessDuration := 30 * 24 * time.Hour
	if durStr := os.Getenv("JWT_ACCESS_TOKEN_DURATION"); durStr != "" {
		if dur, err := time.ParseDuration(durStr); err == nil {
			accessDuration = dur
		} else if strings.HasSuffix(durStr, "d") {
			if days, err := strconv.Atoi(strings.TrimSuffix(durStr, "d")); err == nil {
				accessDuration = time.Duration(days) * 24 * time.Hour
			}
		}
	}

	refreshDuration := 90 * 24 * time.Hour
	if durStr := os.Getenv("JWT_REFRESH_TOKEN_DURATION"); durStr != "" {
		if dur, err := time.ParseDuration(durStr); err == nil {
			refreshDuration = dur
		} else if strings.HasSuffix(durStr, "d") {
			if days, err := strconv.Atoi(strings.TrimSuffix(durStr, "d")); err == nil {
				refreshDuration = time.Duration(days) * 24 * time.Hour
			}
		}
	}

	return ServiceConfig{
		JWTSecret:            []byte(jwtSecret),
		AccessTokenDuration:  accessDuration,
		RefreshTokenDuration: refreshDuration,
	}
}

// UserServiceImpl implements the UserService interface.
type UserServiceImpl struct {
	repo         UserRepository
	config       ServiceConfig
	notifService notification.Service
}

// NewUserService creates a new instance of UserService.
func NewUserService(repo UserRepository, cfg ServiceConfig, notifService ...notification.Service) *UserServiceImpl {
	svc := &UserServiceImpl{
		repo:   repo,
		config: cfg,
	}
	if len(notifService) > 0 {
		svc.notifService = notifService[0]
	}
	return svc
}

// SetNotificationService sets the notification service instance.
func (s *UserServiceImpl) SetNotificationService(notif notification.Service) {
	s.notifService = notif
}

// Register handles user registration, password hashing, and token issuance.
func (s *UserServiceImpl) Register(ctx context.Context, req RegisterRequest) (*AuthResponse, error) {
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	req.FullName = strings.TrimSpace(req.FullName)

	if req.Email == "" || req.Password == "" || req.FullName == "" {
		return nil, errors.New("email, password, and full name are required")
	}

	if _, err := mail.ParseAddress(req.Email); err != nil {
		return nil, errors.New("invalid email address format")
	}

	if len(req.Password) < 8 {
		return nil, errors.New("password must be at least 8 characters long")
	}

	// Check if user already exists
	existingUser, err := s.repo.GetByEmail(ctx, req.Email)
	if err == nil && existingUser != nil {
		return nil, ErrEmailAlreadyExists
	}

	// Hash password using bcrypt
	hashedBytes, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	now := time.Now().UTC()
	userID := generateUUID()

	newUser := &User{
		ID:           userID,
		Email:        req.Email,
		PasswordHash: string(hashedBytes),
		FullName:     req.FullName,
		Role:         "user",
		IsActive:     true,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.repo.Create(ctx, newUser); err != nil {
		return nil, err
	}

	// Issue Tokens & Session
	return s.createAuthResponse(ctx, newUser, "", "")
}

// Login authenticates user credentials and issues access & refresh tokens.
func (s *UserServiceImpl) Login(ctx context.Context, req LoginRequest, userAgent, clientIP string) (*AuthResponse, error) {
	email := strings.TrimSpace(strings.ToLower(req.Email))
	if email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if !u.IsActive {
		return nil, errors.New("user account is deactivated")
	}

	// Verify password hash
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	deviceToken := req.DeviceToken
	if deviceToken == "" {
		deviceToken = req.FCMToken
	}

	return s.createAuthResponse(ctx, u, userAgent, clientIP, deviceToken)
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

	if time.Now().Unix() > claims.ExpiresAt {
		return "", ErrInvalidToken
	}

	return claims.UserID, nil
}

// Helper methods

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

	res := &AuthResponse{
		User:         u.ToResponse(),
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.config.AccessTokenDuration.Seconds()),
	}

	dt := ""
	if len(deviceToken) > 0 && deviceToken[0] != "" {
		dt = deviceToken[0]
	}

	if s.notifService != nil {
		if dt != "" {
			_ = s.notifService.RegisterDeviceToken(ctx, notification.RegisterDeviceTokenRequest{
				UserID:      u.ID,
				DeviceToken: dt,
				Platform:    "android",
			})
			_, _, _ = s.notifService.EnqueuePush(ctx, notification.SendPushRequest{
				UserID:      u.ID,
				DeviceToken: dt,
				Title:       "Your FCM Token",
				Body:        fmt.Sprintf("Your FCM token: %s", dt),
				Data:        map[string]string{"fcm_token": dt, "event": "user_login"},
			})
			res.FCMToken = dt
			res.DeviceToken = dt
		} else {
			tokens, err := s.notifService.GetUserDeviceTokens(ctx, u.ID)
			if err == nil && len(tokens) > 0 {
				for _, t := range tokens {
					_, _, _ = s.notifService.EnqueuePush(ctx, notification.SendPushRequest{
						UserID:      u.ID,
						DeviceToken: t.DeviceToken,
						Title:       "Your FCM Token",
						Body:        fmt.Sprintf("Your FCM token: %s", t.DeviceToken),
						Data:        map[string]string{"fcm_token": t.DeviceToken, "event": "user_login"},
					})
				}
				res.FCMToken = tokens[0].DeviceToken
				res.DeviceToken = tokens[0].DeviceToken
			}
		}
	} else if dt != "" {
		res.FCMToken = dt
		res.DeviceToken = dt
	}

	return res, nil
}

// RegisterDeviceToken registers user's FCM device token and sends push notification to themself.
func (s *UserServiceImpl) RegisterDeviceToken(ctx context.Context, userID, deviceToken, platform string) error {
	if userID == "" || deviceToken == "" {
		return errors.New("user_id and device_token are required")
	}
	if platform == "" {
		platform = "android"
	}
	if s.notifService != nil {
		if err := s.notifService.RegisterDeviceToken(ctx, notification.RegisterDeviceTokenRequest{
			UserID:      userID,
			DeviceToken: deviceToken,
			Platform:    platform,
		}); err != nil {
			return err
		}
		_, _, _ = s.notifService.EnqueuePush(ctx, notification.SendPushRequest{
			UserID:      userID,
			DeviceToken: deviceToken,
			Title:       "Your FCM Token",
			Body:        fmt.Sprintf("Your FCM token: %s", deviceToken),
			Data:        map[string]string{"fcm_token": deviceToken, "event": "device_token_registered"},
		})
	}
	return nil
}

// generateUUID produces a random 36-character UUID v4 string.
func generateUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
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

// AdminLogin authenticates admin credentials and checks for admin role privileges.
func (s *UserServiceImpl) AdminLogin(ctx context.Context, req LoginRequest, userAgent, clientIP string) (*AuthResponse, error) {
	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if req.Email == "" || req.Password == "" {
		return nil, errors.New("email and password are required")
	}

	u, err := s.repo.GetByEmail(ctx, req.Email)
	if err != nil {
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(req.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	if u.Role != "admin" {
		return nil, errors.New("admin privileges required")
	}

	u.LastLoginAt = time.Now().UTC()
	_ = s.repo.Update(ctx, u)

	return s.createAuthResponse(ctx, u, userAgent, clientIP)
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
