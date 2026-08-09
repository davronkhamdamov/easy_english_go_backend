package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// SchemaDDL provides PostgreSQL table DDL statements for migration & initialization.
const SchemaDDL = `
CREATE TABLE IF NOT EXISTS users (
    id VARCHAR(64) PRIMARY KEY,
    email VARCHAR(255) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    full_name VARCHAR(255) NOT NULL,
    bio TEXT NOT NULL DEFAULT '',
    avatar_url VARCHAR(512) NOT NULL DEFAULT '',
    role VARCHAR(50) NOT NULL DEFAULT 'student',
    status VARCHAR(50) NOT NULL DEFAULT 'active',
    target_band NUMERIC(3,1) NOT NULL DEFAULT 7.0,
    current_band NUMERIC(3,1) NOT NULL DEFAULT 6.0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_login_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_users_email ON users(email);

CREATE TABLE IF NOT EXISTS user_sessions (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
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

// InitSchema creates tables, indexes, and seeds initial users if table is empty.
func (r *PostgresRepository) InitSchema(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, SchemaDDL)
	if err != nil {
		return fmt.Errorf("failed to initialize user schema: %w", err)
	}

	var count int
	err = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	if err == nil && count == 0 {
		r.seedInitialData(ctx)
	}

	return nil
}

func (r *PostgresRepository) seedInitialData(ctx context.Context) {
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
			TargetBand:   7.5,
			CurrentBand:  6.5,
			AvatarURL:    "https://images.unsplash.com/photo-1534528741775-53994a69daeb?w=150",
			IsActive:     true,
			CreatedAt:    now.Add(-10 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now.Add(-2 * time.Hour),
		},
		{
			ID:           "usr_admin_001",
			Email:        "admin.lead@easyielts.com",
			PasswordHash: string(adminHash),
			FullName:     "Antigravity Lead Admin",
			Role:         "admin",
			Status:       "active",
			TargetBand:   9.0,
			CurrentBand:  9.0,
			IsActive:     true,
			CreatedAt:    now.Add(-180 * 24 * time.Hour),
			UpdatedAt:    now,
			LastLoginAt:  now,
		},
	}

	for _, u := range initialUsers {
		_ = r.Create(ctx, u)
	}
}

// Create inserts a new user record into PostgreSQL.
func (r *PostgresRepository) Create(ctx context.Context, u *User) error {
	status := u.Status
	if status == "" {
		status = "active"
	}
	query := `
		INSERT INTO users (id, email, password_hash, full_name, bio, avatar_url, role, status, target_band, current_band, is_active, created_at, updated_at, last_login_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
	`
	_, err := r.db.ExecContext(ctx, query,
		u.ID,
		u.Email,
		u.PasswordHash,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.Role,
		status,
		u.TargetBand,
		u.CurrentBand,
		u.IsActive,
		u.CreatedAt,
		u.UpdatedAt,
		u.LastLoginAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}
	return nil
}

// GetByID fetches a user by their unique ID.
func (r *PostgresRepository) GetByID(ctx context.Context, id string) (*User, error) {
	query := `
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, target_band, current_band, is_active, created_at, updated_at, last_login_at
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
		&u.Status,
		&u.TargetBand,
		&u.CurrentBand,
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.LastLoginAt,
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
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, target_band, current_band, is_active, created_at, updated_at, last_login_at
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
		&u.Status,
		&u.TargetBand,
		&u.CurrentBand,
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.LastLoginAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to query user by email: %w", err)
	}
	return u, nil
}

// List returns users matching search, role, and status filters.
func (r *PostgresRepository) List(ctx context.Context, search, role, status string) ([]*User, error) {
	query := `SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, target_band, current_band, is_active, created_at, updated_at, last_login_at FROM users WHERE 1=1`
	var args []interface{}
	argIdx := 1

	if search != "" {
		query += fmt.Sprintf(" AND (LOWER(full_name) LIKE $%d OR LOWER(email) LIKE $%d)", argIdx, argIdx)
		args = append(args, "%"+strings.ToLower(search)+"%")
		argIdx++
	}
	if role != "" && role != "all" {
		query += fmt.Sprintf(" AND role = $%d", argIdx)
		args = append(args, role)
		argIdx++
	}
	if status != "" && status != "all" {
		query += fmt.Sprintf(" AND status = $%d", argIdx)
		args = append(args, status)
		argIdx++
	}
	query += " ORDER BY created_at DESC"

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query users: %w", err)
	}
	defer rows.Close()

	users := []*User{}
	for rows.Next() {
		u := &User{}
		if err := rows.Scan(
			&u.ID,
			&u.Email,
			&u.PasswordHash,
			&u.FullName,
			&u.Bio,
			&u.AvatarURL,
			&u.Role,
			&u.Status,
			&u.TargetBand,
			&u.CurrentBand,
			&u.IsActive,
			&u.CreatedAt,
			&u.UpdatedAt,
			&u.LastLoginAt,
		); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, nil
}

// Update updates a user's editable profile fields in PostgreSQL.
func (r *PostgresRepository) Update(ctx context.Context, u *User) error {
	u.UpdatedAt = time.Now().UTC()
	query := `
		UPDATE users
		SET full_name = $1, bio = $2, avatar_url = $3, role = $4, status = $5, target_band = $6, current_band = $7, is_active = $8, updated_at = $9, last_login_at = $10
		WHERE id = $11
	`
	res, err := r.db.ExecContext(ctx, query,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.Role,
		u.Status,
		u.TargetBand,
		u.CurrentBand,
		u.IsActive,
		u.UpdatedAt,
		u.LastLoginAt,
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
			TargetBand:   7.5,
			CurrentBand:  6.5,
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
			TargetBand:   8.0,
			CurrentBand:  7.0,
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
			TargetBand:   9.0,
			CurrentBand:  9.0,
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
			TargetBand:   6.5,
			CurrentBand:  5.5,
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
			TargetBand:   9.0,
			CurrentBand:  9.0,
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
			TargetBand:   7.0,
			CurrentBand:  6.0,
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
	if u.Role != "" {
		existing.Role = u.Role
	}
	if u.Status != "" {
		existing.Status = u.Status
		existing.IsActive = u.Status != "suspended"
	}
	if u.TargetBand > 0 {
		existing.TargetBand = u.TargetBand
	}
	if u.CurrentBand > 0 {
		existing.CurrentBand = u.CurrentBand
	}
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

