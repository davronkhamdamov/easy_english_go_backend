package user

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// MemoryRepository implements UserRepository using thread-safe in-memory storage.
type MemoryRepository struct {
	mu         sync.RWMutex
	users      map[string]*User
	byEmail    map[string]*User
	sessions   map[string]*UserSession
	reusableAt map[string]time.Time
	avatars    map[string]*ProfileAvatar
}

// NewMemoryRepository initializes MemoryRepository and seeds initial admin/user accounts.
func NewMemoryRepository() *MemoryRepository {
	repo := &MemoryRepository{
		users:      make(map[string]*User),
		byEmail:    make(map[string]*User),
		sessions:   make(map[string]*UserSession),
		reusableAt: make(map[string]time.Time),
		avatars:    make(map[string]*ProfileAvatar),
	}
	repo.seedInitialData()
	return repo
}

func (m *MemoryRepository) seedInitialData() {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Seed Admin User (password: "admin2026")
	adminHash, _ := bcrypt.GenerateFromPassword([]byte("admin2026"), bcrypt.DefaultCost)
	userHash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	now := time.Now().UTC()

	initialUsers := []*User{
		{
			ID:           "usr_student_101",
			Email:        "ronald.richards@gmail.com",
			PasswordHash: string(userHash),
			FullName:     "Ronald Richards",
			Role:         "student",
			Status:       "active",
			AvatarURL:    "https://images.unsplash.com/photo-1534528741775-53994a69daeb?w=150",
			IsActive:     true,
			CreatedAt:    now.Add(-10 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-2 * time.Hour),
		},
		{
			ID:           "usr_student_102",
			Email:        "alice.smith@university.edu",
			PasswordHash: string(userHash),
			FullName:     "Alice Smith",
			Role:         "student",
			Status:       "active",
			AvatarURL:    "https://images.unsplash.com/photo-1494790108377-be9c29b29330?w=150",
			IsActive:     true,
			CreatedAt:    now.Add(-15 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-6 * time.Hour),
		},
		{
			ID:           "usr_instructor_201",
			Email:        "dr.marcus.vance@easyielts.com",
			PasswordHash: string(userHash),
			FullName:     "Dr. Marcus Vance",
			Role:         "instructor",
			Status:       "active",
			AvatarURL:    "https://images.unsplash.com/photo-1507003211169-0a1dd7228f2d?w=150",
			IsActive:     true,
			CreatedAt:    now.Add(-60 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-1 * time.Hour),
		},
		{
			ID:           "usr_student_103",
			Email:        "dmitry.volkov@tech.ru",
			PasswordHash: string(userHash),
			FullName:     "Dmitry Volkov",
			Role:         "student",
			Status:       "pending",
			IsActive:     true,
			CreatedAt:    now.Add(-2 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-2 * 24 * time.Hour),
		},
		{
			ID:           "usr_admin_001",
			Email:        "admin.lead@easyielts.com",
			PasswordHash: string(adminHash),
			FullName:     "Antigravity Lead Admin",
			Role:         "admin",
			Status:       "active",
			IsActive:     true,
			CreatedAt:    now.Add(-180 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now,
		},
		{
			ID:           "usr_student_104",
			Email:        "malika.karimova@gmail.com",
			PasswordHash: string(userHash),
			FullName:     "Malika Karimova",
			Role:         "student",
			Status:       "suspended",
			IsActive:     false,
			CreatedAt:    now.Add(-40 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-10 * 24 * time.Hour),
		},
	}

	for _, u := range initialUsers {
		m.users[u.ID] = u
		m.byEmail[u.Email] = u
	}
}

func (m *MemoryRepository) List(ctx context.Context, search, role, status string) ([]*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	searchLower := strings.ToLower(strings.TrimSpace(search))
	roleLower := strings.ToLower(strings.TrimSpace(role))
	statusLower := strings.ToLower(strings.TrimSpace(status))

	result := []*User{}
	for _, u := range m.users {
		if searchLower != "" {
			matchesName := strings.Contains(strings.ToLower(u.FullName), searchLower)
			matchesEmail := strings.Contains(strings.ToLower(u.Email), searchLower)
			if !matchesName && !matchesEmail {
				continue
			}
		}
		if roleLower != "" && roleLower != "all" && strings.ToLower(u.Role) != roleLower {
			continue
		}
		userStatus := u.Status
		if userStatus == "" {
			if u.IsActive {
				userStatus = "active"
			} else {
				userStatus = "suspended"
			}
		}
		if statusLower != "" && statusLower != "all" && strings.ToLower(userStatus) != statusLower {
			continue
		}
		result = append(result, u)
	}

	return result, nil
}

func (m *MemoryRepository) Create(ctx context.Context, u *User) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if time.Now().Before(m.reusableAt[u.ID]) {
		return ErrUnauthorized
	}
	delete(m.reusableAt, u.ID)
	if _, exists := m.byEmail[u.Email]; exists {
		return ErrEmailAlreadyExists
	}
	m.users[u.ID] = u
	m.byEmail[u.Email] = u
	return nil
}

func (m *MemoryRepository) GetByID(ctx context.Context, id string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	u, exists := m.users[id]
	if !exists {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (m *MemoryRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	u, exists := m.byEmail[email]
	if !exists {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (m *MemoryRepository) Update(ctx context.Context, u *User) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, exists := m.users[u.ID]
	if !exists {
		return ErrUserNotFound
	}
	if u.FullName != "" {
		existing.FullName = u.FullName
	}
	if u.Email != "" && u.Email != existing.Email {
		delete(m.byEmail, existing.Email)
		existing.Email = u.Email
		m.byEmail[u.Email] = existing
	}
	if u.Bio != "" {
		existing.Bio = u.Bio
	}
	if u.AvatarURL != "" {
		existing.AvatarURL = u.AvatarURL
	}
	if avatar := m.avatars[u.ID]; avatar != nil && avatar.URL != existing.AvatarURL {
		delete(m.avatars, u.ID)
	}
	if u.Role != "" {
		existing.Role = u.Role
	}
	if u.Status != "" {
		existing.Status = u.Status
		existing.IsActive = u.Status != "suspended"
	}
	existing.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryRepository) EditProfile(ctx context.Context, userID string, fullName *string, avatar *ProfileAvatar) (*User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.users[userID]
	if !ok || !existing.IsActive {
		return nil, ErrUserNotFound
	}

	updated := *existing
	if fullName != nil {
		updated.FullName = *fullName
	}
	if avatar != nil {
		m.avatars[userID] = avatar
		updated.AvatarURL = avatar.URL
	}
	updated.UpdatedAt = time.Now().UTC()
	m.users[userID] = &updated
	m.byEmail[updated.Email] = &updated
	result := updated
	return &result, nil
}

func (m *MemoryRepository) GetProfileAvatar(ctx context.Context, key string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for userID, avatar := range m.avatars {
		user := m.users[userID]
		if avatar.Key == key && user.IsActive && user.AvatarURL == avatar.URL {
			return bytes.Clone(avatar.Data), nil
		}
	}
	return nil, ErrUserNotFound
}

func (m *MemoryRepository) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	u, exists := m.users[id]
	if !exists {
		return ErrUserNotFound
	}
	delete(m.users, id)
	delete(m.avatars, id)
	delete(m.byEmail, u.Email)
	m.reusableAt[id] = time.Now().Add(2 * time.Hour)
	return nil
}

func (m *MemoryRepository) CreateSession(ctx context.Context, s *UserSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.sessions[s.RefreshToken] = s
	return nil
}

func (m *MemoryRepository) GetSessionByRefreshToken(ctx context.Context, token string) (*UserSession, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	s, exists := m.sessions[token]
	if !exists {
		return nil, ErrSessionNotFound
	}
	return s, nil
}

func (m *MemoryRepository) RevokeSession(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, s := range m.sessions {
		if s.ID == sessionID {
			s.IsRevoked = true
			return nil
		}
	}
	return nil
}

func (m *MemoryRepository) RevokeAllUserSessions(ctx context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, s := range m.sessions {
		if s.UserID == userID {
			s.IsRevoked = true
		}
	}
	return nil
}
