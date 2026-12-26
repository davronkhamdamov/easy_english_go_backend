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

// User represents the core user authentication identity model.
type User struct {
	ID              string    `json:"id"`
	Email           string    `json:"email"`
	PasswordHash    string    `json:"-"`
	FirebaseSubject string    `json:"-"`
	FullName        string    `json:"full_name"`
	Bio             string    `json:"bio,omitempty"`
	AvatarURL       string    `json:"avatar_url,omitempty"`
	Role            string    `json:"role"`
	Status          string    `json:"status"` // active, pending, suspended
	IsActive        bool      `json:"is_active"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	LastLoginAt     time.Time `json:"last_login_at,omitempty"`
}

// UserResponse is the safe public representation of a User model.
type UserResponse struct {
	ID               string    `json:"id"`
	Email            string    `json:"email"`
	FullName         string    `json:"full_name"`
	Bio              string    `json:"bio,omitempty"`
	AvatarURL        string    `json:"avatar_url,omitempty"`
	Role             string    `json:"role"`
	Status           string    `json:"status"`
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
		IsActive:    u.IsActive,
		CreatedAt:   u.CreatedAt,
		UpdatedAt:   u.UpdatedAt,
		LastLoginAt: u.LastLoginAt,
	}
}

// UserRepository defines the persistence contract for user data in PostgreSQL.
type UserRepository interface {
	Create(ctx context.Context, user *User) error
	GetByID(ctx context.Context, id string) (*User, error)
	GetByEmail(ctx context.Context, email string) (*User, error)
	List(ctx context.Context, search, role, status string) ([]*User, error)
	Update(ctx context.Context, user *User) error
	EditProfile(ctx context.Context, userID string, fullName *string, avatar *ProfileAvatar) (*User, error)
	GetProfileAvatar(ctx context.Context, key string) ([]byte, error)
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
	EditProfile(ctx context.Context, userID string, req EditProfileRequest, origin string) (*UserResponse, error)
	GetProfileAvatar(ctx context.Context, key string) ([]byte, error)
	ListUsers(ctx context.Context, search, role, status string) ([]*UserResponse, error)
	AdminCreateUser(ctx context.Context, req AdminCreateUserRequest) (*UserResponse, error)
	AdminUpdateUser(ctx context.Context, id string, req AdminUpdateUserRequest) (*UserResponse, error)
	AdminDeleteUser(ctx context.Context, id string) error
	Logout(ctx context.Context, refreshToken string) error
	ValidateToken(tokenString string) (string, error) // Returns UserID if valid
	RegisterDeviceToken(ctx context.Context, userID, deviceToken, platform string) error
}
