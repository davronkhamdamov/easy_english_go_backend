package user

import (
	"context"
	"errors"
	"time"
)

// Common domain errors
var (
	ErrUserNotFound       = errors.New("user not found")
	ErrEmailAlreadyExists = errors.New("email address already registered")
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrInvalidToken       = errors.New("invalid or expired token")
	ErrSessionNotFound    = errors.New("user session not found or revoked")
	ErrUnauthorized       = errors.New("unauthorized access")
)

// User represents the core user domain model.
type User struct {
	ID           string    `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	Bio          string    `json:"bio,omitempty"`
	AvatarURL    string    `json:"avatar_url,omitempty"`
	Role         string    `json:"role"`
	Status       string    `json:"status"` // active, pending, suspended
	TargetBand   float64   `json:"target_band,omitempty"`
	CurrentBand  float64   `json:"current_band,omitempty"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	LastLoginAt  time.Time `json:"last_login_at,omitempty"`
}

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

// DTOs for HTTP payloads

// RegisterRequest holds fields required for user registration.
type RegisterRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	FullName string `json:"full_name"`
}

// LoginRequest holds fields required for user authentication.
type LoginRequest struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DeviceToken string `json:"device_token,omitempty"`
	FCMToken    string `json:"fcm_token,omitempty"`
}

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

// AdminCreateUserRequest holds fields for admin user creation.
type AdminCreateUserRequest struct {
	Email       string  `json:"email"`
	Password    string  `json:"password,omitempty"`
	FullName    string  `json:"full_name"`
	Role        string  `json:"role"`
	Status      string  `json:"status"`
	TargetBand  float64 `json:"target_band,omitempty"`
	CurrentBand float64 `json:"current_band,omitempty"`
	AvatarURL   string  `json:"avatar_url,omitempty"`
}

// AdminUpdateUserRequest holds fields for admin user updates.
type AdminUpdateUserRequest struct {
	Email       string  `json:"email,omitempty"`
	FullName    string  `json:"full_name,omitempty"`
	Role        string  `json:"role,omitempty"`
	Status      string  `json:"status,omitempty"`
	TargetBand  float64 `json:"target_band,omitempty"`
	CurrentBand float64 `json:"current_band,omitempty"`
	AvatarURL   string  `json:"avatar_url,omitempty"`
	IsActive    *bool   `json:"is_active,omitempty"`
}

// RefreshTokenRequest holds the refresh token for issuing a new access token.
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// UserResponse is the safe public representation of a User model.
type UserResponse struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	FullName    string    `json:"full_name"`
	Bio         string    `json:"bio,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	TargetBand  float64   `json:"target_band,omitempty"`
	CurrentBand float64   `json:"current_band,omitempty"`
	DeviceTokens     []string  `json:"device_tokens,omitempty"`
	DeviceTokenCount int       `json:"device_token_count"`
	IsActive         bool      `json:"is_active"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	LastLoginAt      time.Time `json:"last_login_at,omitempty"`
}

// ToResponse maps a domain User to safe UserResponse DTO.
func (u *User) ToResponse() *UserResponse {
	status := u.Status
	if status == "" {
		if u.IsActive {
			status = "active"
		} else {
			status = "suspended"
		}
	}
	return &UserResponse{
		ID:          u.ID,
		Email:       u.Email,
		FullName:    u.FullName,
		Bio:         u.Bio,
		AvatarURL:   u.AvatarURL,
		Role:        u.Role,
		Status:      status,
		TargetBand:  u.TargetBand,
		CurrentBand: u.CurrentBand,
		IsActive:    u.IsActive,
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
		LastLoginAt: u.LastLoginAt,
	}
}

// AuthResponse represents the successful login/registration payload.
type AuthResponse struct {
	User         *UserResponse `json:"user"`
	AccessToken  string        `json:"access_token"`
	RefreshToken string        `json:"refresh_token"`
	TokenType    string        `json:"token_type"`
	ExpiresIn    int64         `json:"expires_in"` // Token lifetime in seconds
	FCMToken     string        `json:"fcm_token,omitempty"`
	DeviceToken  string        `json:"device_token,omitempty"`
}

// Domain Interfaces

// UserRepository defines the persistence contract for user data in PostgreSQL.
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	GetByID(ctx context.Context, id string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	List(ctx context.Context, search, role, status string) ([]*User, error)
	Update(ctx context.Context, user *User) error
	Delete(ctx context.Context, id string) error

	// Session management
	CreateSession(ctx context.Context, session *UserSession) error
	GetSessionByRefreshToken(ctx context.Context, refreshToken string) (*UserSession, error)
	RevokeSession(ctx context.Context, sessionID string) error
	RevokeAllUserSessions(ctx context.Context, userID string) error
}

// UserService defines the business logic contract for user management and authentication.
type UserService interface {
	Register(ctx context.Context, req RegisterRequest) (*AuthResponse, error)
	Login(ctx context.Context, req LoginRequest, userAgent, clientIP string) (*AuthResponse, error)
	AdminLogin(ctx context.Context, req LoginRequest, userAgent, clientIP string) (*AuthResponse, error)
	GoogleLogin(ctx context.Context, idToken string, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error)
	AppleLogin(ctx context.Context, identityToken, fullName, userAgent, clientIP string, deviceToken ...string) (*AuthResponse, error)
	RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error)
	GetProfile(ctx context.Context, userID string) (*UserResponse, error)
	CreateProfile(ctx context.Context, userID string, req CreateProfileRequest) (*UserResponse, error)
	UpdateProfile(ctx context.Context, userID string, req UpdateProfileRequest) (*UserResponse, error)
	ListUsers(ctx context.Context, search, role, status string) ([]*UserResponse, error)
	AdminCreateUser(ctx context.Context, req AdminCreateUserRequest) (*UserResponse, error)
	AdminUpdateUser(ctx context.Context, id string, req AdminUpdateUserRequest) (*UserResponse, error)
	AdminDeleteUser(ctx context.Context, id string) error
	Logout(ctx context.Context, refreshToken string) error
	ValidateToken(tokenString string) (string, error) // Returns UserID if valid
	RegisterDeviceToken(ctx context.Context, userID, deviceToken, platform string) error
}
