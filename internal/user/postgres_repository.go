package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_login_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

ALTER TABLE users ADD COLUMN IF NOT EXISTS firebase_subject VARCHAR(128) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_key UUID;
ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_image BYTEA;
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_avatar_key ON users(avatar_key) WHERE avatar_key IS NOT NULL;

CREATE TABLE IF NOT EXISTS deleted_user_ids (
    user_id VARCHAR(64) PRIMARY KEY,
    reusable_at TIMESTAMPTZ NOT NULL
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
func (r *PostgresRepository) InitSchema(ctx context.Context, seedDemoUsers bool) error {
	_, err := r.db.ExecContext(ctx, SchemaDDL)
	if err != nil {
		return fmt.Errorf("failed to initialize user schema: %w", err)
	}

	var count int
	err = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
	if err == nil && count == 0 && seedDemoUsers {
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
		INSERT INTO users (id, email, password_hash, full_name, bio, avatar_url, role, status, is_active, created_at, updated_at, last_login_at, firebase_subject)
		SELECT $1::varchar, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13
        WHERE NOT EXISTS (
            SELECT 1 FROM deleted_user_ids WHERE user_id = $1 AND reusable_at > CURRENT_TIMESTAMP
        )
	`
	res, err := r.db.ExecContext(ctx, query,
		u.ID,
		u.Email,
		u.PasswordHash,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.Role,
		status,
		u.IsActive,
		u.CreatedAt,
		u.UpdatedAt,
		u.LastLoginAt,
		u.FirebaseSubject,
	)
	if err != nil {
		return fmt.Errorf("failed to create user: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return ErrUnauthorized
	}
	return nil
}

// GetByID fetches a user by their unique ID.
func (r *PostgresRepository) GetByID(ctx context.Context, id string) (*User, error) {
	query := `
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, is_active, created_at, updated_at, last_login_at, firebase_subject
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
		&u.IsActive,
		&u.CreatedAt,
		&u.UpdatedAt,
		&u.LastLoginAt,
		&u.FirebaseSubject,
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
		SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, is_active, created_at, updated_at, last_login_at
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
	query := `SELECT id, email, password_hash, full_name, bio, avatar_url, role, status, is_active, created_at, updated_at, last_login_at FROM users WHERE 1=1`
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
		SET full_name = $1, bio = $2, avatar_url = $3, role = $4, status = $5, is_active = $6, updated_at = $7, last_login_at = $8, firebase_subject = COALESCE(NULLIF($10, ''), firebase_subject),
		    avatar_key = CASE WHEN avatar_url = $3 THEN avatar_key END,
		    avatar_image = CASE WHEN avatar_url = $3 THEN avatar_image END
		WHERE id = $9
	`
	res, err := r.db.ExecContext(ctx, query,
		u.FullName,
		u.Bio,
		u.AvatarURL,
		u.Role,
		u.Status,
		u.IsActive,
		u.UpdatedAt,
		u.LastLoginAt,
		u.ID,
		u.FirebaseSubject,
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

func (r *PostgresRepository) EditProfile(ctx context.Context, userID string, fullName *string, avatar *ProfileAvatar) (*User, error) {
	var avatarURL, avatarKey *string
	var avatarData []byte
	if avatar != nil {
		avatarURL, avatarKey, avatarData = &avatar.URL, &avatar.Key, avatar.Data
	}

	const query = `
		UPDATE users
		SET full_name = COALESCE($2, full_name),
		    avatar_url = COALESCE($3, avatar_url),
		    avatar_key = COALESCE($4, avatar_key),
		    avatar_image = COALESCE($5, avatar_image),
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = $1 AND is_active
		RETURNING id, email, full_name, bio, avatar_url, role, status, is_active,
		          created_at, updated_at, last_login_at
	`
	u := &User{}
	err := r.db.QueryRowContext(ctx, query, userID, fullName, avatarURL, avatarKey, avatarData).Scan(
		&u.ID, &u.Email, &u.FullName, &u.Bio, &u.AvatarURL, &u.Role, &u.Status, &u.IsActive,
		&u.CreatedAt, &u.UpdatedAt, &u.LastLoginAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return u, err
}

func (r *PostgresRepository) GetProfileAvatar(ctx context.Context, key string) ([]byte, error) {
	var data []byte
	err := r.db.QueryRowContext(ctx, `
		SELECT avatar_image FROM users WHERE avatar_key = $1 AND is_active
	`, key).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	return data, err
}

// Delete removes a user record by ID.
func (r *PostgresRepository) Delete(ctx context.Context, id string) error {
	query := `
        WITH deleted AS (DELETE FROM users WHERE id = $1 RETURNING id)
        INSERT INTO deleted_user_ids (user_id, reusable_at)
        SELECT id, CURRENT_TIMESTAMP + INTERVAL '2 hours' FROM deleted
        ON CONFLICT (user_id) DO UPDATE SET reusable_at = EXCLUDED.reusable_at
    `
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
