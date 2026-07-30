package user

import (
	"context"
	"errors"
	"testing"
	"time"
)

// MockUserRepository is an in-memory test double implementing UserRepository.
type MockUserRepository struct {
	users    map[string]*User
	byEmail  map[string]*User
	sessions map[string]*UserSession
}

func NewMockUserRepository() *MockUserRepository {
	return &MockUserRepository{
		users:    make(map[string]*User),
		byEmail:  make(map[string]*User),
		sessions: make(map[string]*UserSession),
	}
}

func (m *MockUserRepository) Create(ctx context.Context, u *User) error {
	if _, exists := m.byEmail[u.Email]; exists {
		return ErrEmailAlreadyExists
	}
	m.users[u.ID] = u
	m.byEmail[u.Email] = u
	return nil
}

func (m *MockUserRepository) GetByID(ctx context.Context, id string) (*User, error) {
	u, ok := m.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (m *MockUserRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	u, ok := m.byEmail[email]
	if !ok {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (m *MockUserRepository) Update(ctx context.Context, u *User) error {
	if _, ok := m.users[u.ID]; !ok {
		return ErrUserNotFound
	}
	m.users[u.ID] = u
	m.byEmail[u.Email] = u
	return nil
}

func (m *MockUserRepository) Delete(ctx context.Context, id string) error {
	u, ok := m.users[id]
	if !ok {
		return ErrUserNotFound
	}
	delete(m.users, id)
	delete(m.byEmail, u.Email)
	return nil
}

func (m *MockUserRepository) CreateSession(ctx context.Context, s *UserSession) error {
	m.sessions[s.RefreshToken] = s
	return nil
}

func (m *MockUserRepository) GetSessionByRefreshToken(ctx context.Context, refreshToken string) (*UserSession, error) {
	s, ok := m.sessions[refreshToken]
	if !ok {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

func (m *MockUserRepository) RevokeSession(ctx context.Context, sessionID string) error {
	for _, s := range m.sessions {
		if s.ID == sessionID {
			s.IsRevoked = true
			return nil
		}
	}
	return nil
}

func (m *MockUserRepository) RevokeAllUserSessions(ctx context.Context, userID string) error {
	for _, s := range m.sessions {
		if s.UserID == userID {
			s.IsRevoked = true
		}
	}
	return nil
}

func TestUserService_RegisterAndLogin(t *testing.T) {
	repo := NewMockUserRepository()
	cfg := DefaultServiceConfig("test-secret-key")
	svc := NewUserService(repo, cfg)
	ctx := context.Background()

	// 1. Register User
	regReq := RegisterRequest{
		Email:    "test@example.com",
		Password: "password123",
		FullName: "Test User",
	}

	authRes, err := svc.Register(ctx, regReq)
	if err != nil {
		t.Fatalf("Register failed unexpectedly: %v", err)
	}

	if authRes.User.Email != "test@example.com" {
		t.Errorf("Expected email test@example.com, got %s", authRes.User.Email)
	}
	if authRes.AccessToken == "" || authRes.RefreshToken == "" {
		t.Errorf("Tokens must not be empty")
	}

	// 2. Duplicate Registration should fail
	_, err = svc.Register(ctx, regReq)
	if !errors.Is(err, ErrEmailAlreadyExists) {
		t.Errorf("Expected ErrEmailAlreadyExists, got %v", err)
	}

	// 3. Login with Correct Credentials
	loginReq := LoginRequest{
		Email:    "test@example.com",
		Password: "password123",
	}
	loginRes, err := svc.Login(ctx, loginReq, "TestAgent", "127.0.0.1")
	if err != nil {
		t.Fatalf("Login failed unexpectedly: %v", err)
	}
	if loginRes.User.ID != authRes.User.ID {
		t.Errorf("User IDs do not match")
	}

	// 4. Validate JWT Token
	userID, err := svc.ValidateToken(loginRes.AccessToken)
	if err != nil {
		t.Fatalf("ValidateToken failed: %v", err)
	}
	if userID != loginRes.User.ID {
		t.Errorf("Expected userID %s, got %s", loginRes.User.ID, userID)
	}

	// 5. Profile Update
	upReq := UpdateProfileRequest{
		FullName:  "Updated Name",
		Bio:       "Software Developer",
		AvatarURL: "https://example.com/avatar.png",
	}
	updatedProfile, err := svc.UpdateProfile(ctx, userID, upReq)
	if err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	if updatedProfile.FullName != "Updated Name" || updatedProfile.Bio != "Software Developer" {
		t.Errorf("Profile update mismatch")
	}
}

func TestUserService_InvalidJWT(t *testing.T) {
	repo := NewMockUserRepository()
	cfg := DefaultServiceConfig("test-secret-key")
	svc := NewUserService(repo, cfg)

	_, err := svc.ValidateToken("invalid.jwt.token")
	if !errors.Is(err, ErrInvalidToken) {
		t.Errorf("Expected ErrInvalidToken, got %v", err)
	}
}
