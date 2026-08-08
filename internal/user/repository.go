package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// SchemaDDL provides PostgreSQL table DDL statements for migration & initialization.
const SchemaDDL = `
CREATE TABLE IF NOT EXISTS users (
    id VARCHAR(36) PRIMARY KEY,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    full_name VARCHAR(255) NOT NULL,
    bio TEXT NOT NULL DEFAULT '',
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    role VARCHAR(50) NOT NULL DEFAULT 'user',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);

CREATE TABLE IF NOT EXISTS user_sessions (
    id VARCHAR(36) PRIMARY KEY,
    user_id VARCHAR(36) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    refresh_token VARCHAR(512) NOT NULL UNIQUE,
    user_agent TEXT NOT NULL DEFAULT '',
    client_ip VARCHAR(45) NOT NULL DEFAULT '',
    is_revoked BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_user_sessions_refresh_token ON user_sessions(refresh_token);
CREATE INDEX IF NOT EXISTS idx_user_sessions_user_id ON user_sessions(user_id);
`

// PostgresRepository implements UserRepository using PostgreSQL database connection.
type PostgresRepository struct {
	db *sql.DB
}

// NewPostgresRepository initializes a new PostgreSQL user repository.
func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// InitSchema creates tables and indexes if they do not exist.
func (r *PostgresRepository) InitSchema(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, SchemaDDL)
	if err != nil {
		return fmt.Errorf("failed to initialize user schema: %w", err)
	}
	return nil
}

// Create inserts a new user record into PostgreSQL.
func (r *PostgresRepository) Create(ctx context.Context, u *User) error {
	query := `
		INSERT INTO users (id, email, password_hash, full_name, bio, avatar_url, role, is_active, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	_, err := r.db.ExecContext(ctx, query,
		u.ID,
		u.Email,
		u.PasswordHash,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.Role,
		u.IsActive,
		u.CreatedAt,
		u.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}
	return nil
}

// GetByID fetches a user by their unique ID.
func (r *PostgresRepository) GetByID(ctx context.Context, id string) (*User, error) {
	query := `
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, is_active, created_at, updated_at
		FROM users
		WHERE id = $1
	`
	u := &User{}
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&u.ID,
		&u.Email,
		&u.PasswordHash,
		&u.FullName,
		&u.Bio,
		&u.AvatarURL,
		&u.Role,
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to query user by id: %w", err)
	}
	return u, nil
}

// GetByEmail fetches a user by their email address.
func (r *PostgresRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	query := `
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, is_active, created_at, updated_at
		FROM users
		WHERE email = $1
	`
	u := &User{}
	err := r.db.QueryRowContext(ctx, query, email).Scan(
		&u.ID,
		&u.Email,
		&u.PasswordHash,
		&u.FullName,
		&u.Bio,
		&u.AvatarURL,
		&u.Role,
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to query user by email: %w", err)
	}
	return u, nil
}

// Update updates a user's editable profile fields in PostgreSQL.
func (r *PostgresRepository) Update(ctx context.Context, u *User) error {
	u.UpdatedAt = time.Now().UTC()
	query := `
		UPDATE users
		SET full_name = $1, bio = $2, avatar_url = $3, is_active = $4, updated_at = $5
		WHERE id = $6
	`
	res, err := r.db.ExecContext(ctx, query,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.IsActive,
		u.UpdatedAt,
		u.ID,
	)
	if err != nil {
		return fmt.Errorf("failed to update user profile: %w", err)
	}
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrUserNotFound
	}
	return nil
}

// Delete removes a user record by ID.
func (r *PostgresRepository) Delete(ctx context.Context, id string) error {
	query := `DELETE FROM users WHERE id = $1`
	res, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrUserNotFound
	}
	return nil
}

// CreateSession persists a new user session / refresh token record.
func (r *PostgresRepository) CreateSession(ctx context.Context, s *UserSession) error {
	query := `
		INSERT INTO user_sessions (id, user_id, refresh_token, user_agent, client_ip, is_revoked, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`
	_, err := r.db.ExecContext(ctx, query,
		s.ID,
		s.UserID,
		s.RefreshToken,
		s.UserAgent,
		s.ClientIP,
		s.IsRevoked,
		s.ExpiresAt,
		s.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert user session: %w", err)
	}
	return nil
}

// GetSessionByRefreshToken finds a session by its refresh token string.
func (r *PostgresRepository) GetSessionByRefreshToken(ctx context.Context, token string) (*UserSession, error) {
	query := `
		SELECT id, user_id, refresh_token, user_agent, client_ip, is_revoked, expires_at, created_at
		FROM user_sessions
		WHERE refresh_token = $1
	`
	s := &UserSession{}
	err := r.db.QueryRowContext(ctx, query, token).Scan(
		&s.ID,
		&s.UserID,
		&s.RefreshToken,
		&s.UserAgent,
		&s.ClientIP,
		&s.IsRevoked,
		&s.ExpiresAt,
		&s.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrSessionNotFound
		}
		return nil, fmt.Errorf("failed to query session: %w", err)
	}
	return s, nil
}

// RevokeSession marks a session as revoked.
func (r *PostgresRepository) RevokeSession(ctx context.Context, sessionID string) error {
	query := `UPDATE user_sessions SET is_revoked = TRUE WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, sessionID)
	if err != nil {
		return fmt.Errorf("failed to revoke session: %w", err)
	}
	return nil
}

// RevokeAllUserSessions revokes all sessions associated with a specific user.
func (r *PostgresRepository) RevokeAllUserSessions(ctx context.Context, userID string) error {
	query := `UPDATE user_sessions SET is_revoked = TRUE WHERE user_id = $1`
	_, err := r.db.ExecContext(ctx, query, userID)
	if err != nil {
		return fmt.Errorf("failed to revoke user sessions: %w", err)
	}
	return nil
}

// MemoryRepository implements UserRepository using thread-safe in-memory storage.
type MemoryRepository struct {
	mu       sync.RWMutex
	users    map[string]*User
	byEmail  map[string]*User
	sessions map[string]*UserSession
}

// NewMemoryRepository initializes MemoryRepository and seeds initial admin/user accounts.
func NewMemoryRepository() *MemoryRepository {
	repo := &MemoryRepository{
		users:    make(map[string]*User),
		byEmail:  make(map[string]*User),
		sessions: make(map[string]*UserSession),
	}
	repo.seedInitialData()
	return repo
}

func (m *MemoryRepository) seedInitialData() {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Seed Admin User (password: "admin2026")
	adminHash, _ := bcrypt.GenerateFromPassword([]byte("admin2026"), bcrypt.DefaultCost)
	adminUser := &User{
		ID:           "usr_admin_001",
		Email:        "admin.lead@easyielts.com",
		PasswordHash: string(adminHash),
		FullName:     "Antigravity Lead Admin",
		Role:         "admin",
		IsActive:     true,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	m.users[adminUser.ID] = adminUser
	m.byEmail[adminUser.Email] = adminUser

	// Seed Student 1 (password: "password123")
	userHash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	student1 := &User{
		ID:           "usr_student_101",
		Email:        "ronald.richards@gmail.com",
		PasswordHash: string(userHash),
		FullName:     "Ronald Richards",
		Role:         "student",
		IsActive:     true,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	m.users[student1.ID] = student1
	m.byEmail[student1.Email] = student1
}

func (m *MemoryRepository) Create(ctx context.Context, u *User) error {
	m.mu.Lock()
	defer m.mu.Unlock()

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
	existing.FullName = u.FullName
	existing.Bio = u.Bio
	existing.AvatarURL = u.AvatarURL
	existing.IsActive = u.IsActive
	existing.UpdatedAt = time.Now().UTC()
	return nil
}

func (m *MemoryRepository) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	u, exists := m.users[id]
	if !exists {
		return ErrUserNotFound
	}
	delete(m.users, id)
	delete(m.byEmail, u.Email)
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

