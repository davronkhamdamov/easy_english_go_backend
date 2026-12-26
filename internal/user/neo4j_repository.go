package user

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"easy/pkg/database"

	"golang.org/x/crypto/bcrypt"
)

const usersNodeTable = "users"

var usersPrimaryKey = []string{"id"}

var userNeo4jSchema = []string{
	"CREATE CONSTRAINT row_key IF NOT EXISTS FOR (n:Row) REQUIRE n._key IS UNIQUE",
	"CREATE INDEX row_table IF NOT EXISTS FOR (n:Row) ON (n._table)",
	"CREATE CONSTRAINT users_email_unique IF NOT EXISTS FOR (n:T_users) REQUIRE n.email IS UNIQUE",
	"CREATE CONSTRAINT user_sessions_refresh_unique IF NOT EXISTS FOR (n:T_user_sessions) REQUIRE n.refresh_token IS UNIQUE",
	"CREATE INDEX users_created_at IF NOT EXISTS FOR (n:T_users) ON (n.created_at)",
	"CREATE INDEX user_sessions_refresh_token IF NOT EXISTS FOR (n:T_user_sessions) ON (n.refresh_token)",
	"CREATE INDEX user_sessions_user_id IF NOT EXISTS FOR (n:T_user_sessions) ON (n.user_id)",
}

// Neo4jRepository implements UserRepository against the Aura row graph written
// by scripts/neo4j_migrate.py. The PostgreSQL and memory implementations remain
// available for local development and fallback behavior.
type Neo4jRepository struct {
	graph database.GraphQuerier
}

// NewNeo4jRepository wraps the gateway's Aura connection.
func NewNeo4jRepository(graph database.GraphQuerier) *Neo4jRepository {
	return &Neo4jRepository{graph: graph}
}

// InitSchema creates graph constraints/indexes and optionally seeds demo users.
func (r *Neo4jRepository) InitSchema(ctx context.Context, seedDemoUsers bool) error {
	for _, statement := range userNeo4jSchema {
		if _, err := r.graph.Query(ctx, statement, nil); err != nil {
			return fmt.Errorf("initialize Neo4j user schema: %w", err)
		}
	}
	if !seedDemoUsers {
		return nil
	}
	rows, err := r.graph.Query(ctx, "MATCH (u:Row:T_users) RETURN count(u) AS count", nil)
	if err != nil {
		return err
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["count"]) != 0 {
		return nil
	}
	r.seedInitialData(ctx)
	return nil
}

func (r *Neo4jRepository) seedInitialData(ctx context.Context) {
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
	for _, account := range initialUsers {
		_ = r.Create(ctx, account)
	}
}

func userNodeData(u *User) map[string]any {
	status := u.Status
	if status == "" {
		status = "active"
	}
	return map[string]any{
		"id":               u.ID,
		"email":            u.Email,
		"password_hash":    u.PasswordHash,
		"full_name":        u.FullName,
		"bio":              u.Bio,
		"avatar_url":       u.AvatarURL,
		"role":             u.Role,
		"status":           status,
		"is_active":        u.IsActive,
		"created_at":       database.FormatGraphTime(u.CreatedAt),
		"updated_at":       database.FormatGraphTime(u.UpdatedAt),
		"last_login_at":    database.FormatGraphTime(u.LastLoginAt),
		"firebase_subject": u.FirebaseSubject,
	}
}

func userFromGraph(record map[string]any) *User {
	return &User{
		ID:              database.GraphValueString(record["id"]),
		Email:           database.GraphValueString(record["email"]),
		PasswordHash:    database.GraphValueString(record["password_hash"]),
		FirebaseSubject: database.GraphValueString(record["firebase_subject"]),
		FullName:        database.GraphValueString(record["full_name"]),
		Bio:             database.GraphValueString(record["bio"]),
		AvatarURL:       database.GraphValueString(record["avatar_url"]),
		Role:            database.GraphValueString(record["role"]),
		Status:          database.GraphValueString(record["status"]),
		IsActive:        database.GraphValueBool(record["is_active"]),
		CreatedAt:       database.ParseGraphTime(record["created_at"]),
		UpdatedAt:       database.ParseGraphTime(record["updated_at"]),
		LastLoginAt:     database.ParseGraphTime(record["last_login_at"]),
	}
}

func sessionFromGraph(record map[string]any) *UserSession {
	return &UserSession{
		ID:           database.GraphValueString(record["id"]),
		UserID:       database.GraphValueString(record["user_id"]),
		RefreshToken: database.GraphValueString(record["refresh_token"]),
		UserAgent:    database.GraphValueString(record["user_agent"]),
		ClientIP:     database.GraphValueString(record["client_ip"]),
		IsRevoked:    database.GraphValueBool(record["is_revoked"]),
		ExpiresAt:    database.ParseGraphTime(record["expires_at"]),
		CreatedAt:    database.ParseGraphTime(record["created_at"]),
	}
}

func firstUserRecord(rows []map[string]any) (map[string]any, bool) {
	if len(rows) == 0 {
		return nil, false
	}
	record, ok := rows[0]["user"].(map[string]any)
	return record, ok
}

// Create inserts a new user unless the ID is temporarily reserved by a recent
// deletion or the email already exists.
func (r *Neo4jRepository) Create(ctx context.Context, u *User) error {
	now := database.FormatGraphTime(time.Now().UTC())
	rows, err := r.graph.Query(ctx, `
		MATCH (d:Row:T_deleted_user_ids {user_id: $id})
		WHERE d.reusable_at > $now
		RETURN count(d) AS count
	`, map[string]any{"id": u.ID, "now": now})
	if err != nil {
		return fmt.Errorf("failed to check deleted user reservation: %w", err)
	}
	if len(rows) > 0 && database.GraphValueInt(rows[0]["count"]) > 0 {
		return ErrUnauthorized
	}

	rows, err = r.graph.Query(ctx, `
		MATCH (existing:Row:T_users {email: $email})
		RETURN count(existing) AS count
	`, map[string]any{"email": u.Email})
	if err != nil {
		return fmt.Errorf("failed to check existing user email: %w", err)
	}
	if len(rows) > 0 && database.GraphValueInt(rows[0]["count"]) > 0 {
		return ErrEmailAlreadyExists
	}

	props, err := database.GraphRowProperties(usersNodeTable, usersPrimaryKey, userNodeData(u))
	if err != nil {
		return err
	}
	_, err = r.graph.Query(ctx, `
		CREATE (u:Row:T_users)
		SET u = $props
	`, map[string]any{"props": props})
	if err != nil {
		if strings.Contains(err.Error(), "users_email_unique") {
			return ErrEmailAlreadyExists
		}
		return fmt.Errorf("failed to create user: %w", err)
	}
	return nil
}

// GetByID fetches a user by their unique ID.
func (r *Neo4jRepository) GetByID(ctx context.Context, id string) (*User, error) {
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {_key: $key})
		RETURN properties(u) AS user
	`, map[string]any{"key": database.GraphRowKey(usersNodeTable, id)})
	if err != nil {
		return nil, fmt.Errorf("failed to query user by id: %w", err)
	}
	record, ok := firstUserRecord(rows)
	if !ok {
		return nil, ErrUserNotFound
	}
	return userFromGraph(record), nil
}

// GetByEmail fetches a user by email address.
func (r *Neo4jRepository) GetByEmail(ctx context.Context, email string) (*User, error) {
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {email: $email})
		RETURN properties(u) AS user
		LIMIT 1
	`, map[string]any{"email": email})
	if err != nil {
		return nil, fmt.Errorf("failed to query user by email: %w", err)
	}
	record, ok := firstUserRecord(rows)
	if !ok {
		return nil, ErrUserNotFound
	}
	return userFromGraph(record), nil
}

// List returns users matching search, role, and status filters.
func (r *Neo4jRepository) List(ctx context.Context, search, role, status string) ([]*User, error) {
	var filters []string
	params := map[string]any{}
	if search != "" {
		filters = append(filters, "(toLower(coalesce(u.full_name, '')) CONTAINS $search OR toLower(coalesce(u.email, '')) CONTAINS $search)")
		params["search"] = strings.ToLower(search)
	}
	if role != "" && role != "all" {
		filters = append(filters, "u.role = $role")
		params["role"] = role
	}
	if status != "" && status != "all" {
		filters = append(filters, "u.status = $status")
		params["status"] = status
	}
	query := "MATCH (u:Row:T_users)"
	if len(filters) > 0 {
		query += " WHERE " + strings.Join(filters, " AND ")
	}
	query += " RETURN properties(u) AS user ORDER BY u.created_at DESC"

	rows, err := r.graph.Query(ctx, query, params)
	if err != nil {
		return nil, fmt.Errorf("failed to query users: %w", err)
	}
	users := make([]*User, 0, len(rows))
	for _, row := range rows {
		if record, ok := row["user"].(map[string]any); ok {
			users = append(users, userFromGraph(record))
		}
	}
	return users, nil
}

// Update updates a user's editable profile fields.
func (r *Neo4jRepository) Update(ctx context.Context, u *User) error {
	u.UpdatedAt = time.Now().UTC()
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {_key: $key})
		WITH u,
		     u.avatar_url = $avatar_url AS keep_avatar,
		     CASE WHEN $firebase_subject <> ''
		          THEN $firebase_subject
		          ELSE coalesce(u.firebase_subject, '') END AS next_firebase
		SET u.full_name = $full_name,
		    u.bio = $bio,
		    u.avatar_url = $avatar_url,
		    u.role = $role,
		    u.status = $status,
		    u.is_active = $is_active,
		    u.updated_at = $updated_at,
		    u.last_login_at = $last_login_at,
		    u.firebase_subject = next_firebase,
		    u.avatar_key = CASE WHEN keep_avatar THEN u.avatar_key ELSE null END,
		    u.avatar_image = CASE WHEN keep_avatar THEN u.avatar_image ELSE null END
		REMOVE u._hash
		RETURN count(u) AS matched
	`, map[string]any{
		"key":              database.GraphRowKey(usersNodeTable, u.ID),
		"full_name":        u.FullName,
		"bio":              u.Bio,
		"avatar_url":       u.AvatarURL,
		"role":             u.Role,
		"status":           u.Status,
		"is_active":        u.IsActive,
		"updated_at":       database.FormatGraphTime(u.UpdatedAt),
		"last_login_at":    database.FormatGraphTime(u.LastLoginAt),
		"firebase_subject": u.FirebaseSubject,
	})
	if err != nil {
		return fmt.Errorf("failed to update user profile: %w", err)
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["matched"]) == 0 {
		return ErrUserNotFound
	}
	return nil
}

// EditProfile updates the supplied name/avatar fields and returns the updated user.
func (r *Neo4jRepository) EditProfile(ctx context.Context, userID string, fullName *string, avatar *ProfileAvatar) (*User, error) {
	params := map[string]any{
		"key":           database.GraphRowKey(usersNodeTable, userID),
		"set_full_name": fullName != nil,
		"set_avatar":    avatar != nil,
		"full_name":     "",
		"avatar_url":    "",
		"avatar_key":    "",
		"avatar_image":  "",
		"updated_at":    database.FormatGraphTime(time.Now().UTC()),
	}
	if fullName != nil {
		params["full_name"] = *fullName
	}
	if avatar != nil {
		params["avatar_url"] = avatar.URL
		params["avatar_key"] = avatar.Key
		params["avatar_image"] = base64.StdEncoding.EncodeToString(avatar.Data)
	}
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {_key: $key})
		WHERE u.is_active = true
		SET u.full_name = CASE WHEN $set_full_name THEN $full_name ELSE u.full_name END,
		    u.avatar_url = CASE WHEN $set_avatar THEN $avatar_url ELSE u.avatar_url END,
		    u.avatar_key = CASE WHEN $set_avatar THEN $avatar_key ELSE u.avatar_key END,
		    u.avatar_image = CASE WHEN $set_avatar THEN $avatar_image ELSE u.avatar_image END,
		    u.updated_at = $updated_at
		REMOVE u._hash
		RETURN properties(u) AS user
	`, params)
	if err != nil {
		return nil, fmt.Errorf("failed to update user profile: %w", err)
	}
	record, ok := firstUserRecord(rows)
	if !ok {
		return nil, ErrUserNotFound
	}
	return userFromGraph(record), nil
}

// GetProfileAvatar returns the stored avatar bytes for a profile key.
func (r *Neo4jRepository) GetProfileAvatar(ctx context.Context, key string) ([]byte, error) {
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {avatar_key: $key})
		WHERE u.is_active = true
		RETURN u.avatar_image AS image
		LIMIT 1
	`, map[string]any{"key": key})
	if err != nil {
		return nil, fmt.Errorf("failed to query profile avatar: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrUserNotFound
	}
	return database.GraphValueBytes(rows[0]["image"])
}

// Delete removes a user and their sessions, and records the two-hour ID reuse
// reservation. The marker merge and deletes are one Cypher statement so a
// missing user never creates a reservation.
func (r *Neo4jRepository) Delete(ctx context.Context, id string) error {
	now := time.Now().UTC()
	markerProps, err := database.GraphRowProperties(
		"deleted_user_ids",
		[]string{"user_id"},
		map[string]any{
			"user_id":     id,
			"reusable_at": database.FormatGraphTime(now.Add(2 * time.Hour)),
		},
	)
	if err != nil {
		return err
	}
	rows, err := r.graph.Query(ctx, `
		OPTIONAL MATCH (u:Row:T_users {_key: $user_key})
		WITH collect(u) AS found
		WITH [x IN found WHERE x IS NOT NULL] AS users
		WITH size(users) AS deleted, users
		FOREACH (x IN users | DETACH DELETE x)
		FOREACH (_ IN CASE WHEN deleted > 0 THEN [1] ELSE [] END |
			MERGE (d:Row:T_deleted_user_ids {_key: $marker_key})
			SET d = $marker_props
		)
		WITH deleted
		OPTIONAL MATCH (s:Row:T_user_sessions)
		WHERE deleted > 0 AND s.user_id = $user_id
		WITH deleted, collect(s) AS sessions
		FOREACH (x IN sessions | DETACH DELETE x)
		RETURN deleted
	`, map[string]any{
		"user_key":     database.GraphRowKey(usersNodeTable, id),
		"user_id":      id,
		"marker_key":   database.GraphRowKey("deleted_user_ids", id),
		"marker_props": markerProps,
	})
	if err != nil {
		return fmt.Errorf("failed to delete user: %w", err)
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["deleted"]) == 0 {
		return ErrUserNotFound
	}
	return nil
}

// CreateSession persists a new refresh-token session.
func (r *Neo4jRepository) CreateSession(ctx context.Context, s *UserSession) error {
	props, err := database.GraphRowProperties(
		"user_sessions",
		[]string{"id"},
		map[string]any{
			"id":            s.ID,
			"user_id":       s.UserID,
			"refresh_token": s.RefreshToken,
			"user_agent":    s.UserAgent,
			"client_ip":     s.ClientIP,
			"is_revoked":    s.IsRevoked,
			"expires_at":    database.FormatGraphTime(s.ExpiresAt),
			"created_at":    database.FormatGraphTime(s.CreatedAt),
		},
	)
	if err != nil {
		return err
	}
	rows, err := r.graph.Query(ctx, `
		MATCH (u:Row:T_users {_key: $user_key})
		CREATE (s:Row:T_user_sessions)
		SET s = $props
		CREATE (s)-[:FK {column: 'user_id', name: 'user_sessions_user_id_fkey'}]->(u)
		RETURN count(s) AS created
	`, map[string]any{
		"user_key": database.GraphRowKey(usersNodeTable, s.UserID),
		"props":    props,
	})
	if err != nil {
		return fmt.Errorf("failed to insert user session: %w", err)
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["created"]) == 0 {
		return fmt.Errorf("failed to insert user session: user not found")
	}
	return nil
}

// GetSessionByRefreshToken finds a session by refresh token.
func (r *Neo4jRepository) GetSessionByRefreshToken(ctx context.Context, token string) (*UserSession, error) {
	rows, err := r.graph.Query(ctx, `
		MATCH (s:Row:T_user_sessions {refresh_token: $token})
		RETURN properties(s) AS session
		LIMIT 1
	`, map[string]any{"token": token})
	if err != nil {
		return nil, fmt.Errorf("failed to query session: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrSessionNotFound
	}
	record, ok := rows[0]["session"].(map[string]any)
	if !ok {
		return nil, ErrSessionNotFound
	}
	return sessionFromGraph(record), nil
}

// RevokeSession marks one session as revoked.
func (r *Neo4jRepository) RevokeSession(ctx context.Context, sessionID string) error {
	_, err := r.graph.Query(ctx, `
		MATCH (s:Row:T_user_sessions {_key: $key})
		SET s.is_revoked = true
		REMOVE s._hash
	`, map[string]any{"key": database.GraphRowKey("user_sessions", sessionID)})
	if err != nil {
		return fmt.Errorf("failed to revoke session: %w", err)
	}
	return nil
}

// RevokeAllUserSessions marks every session for a user as revoked.
func (r *Neo4jRepository) RevokeAllUserSessions(ctx context.Context, userID string) error {
	_, err := r.graph.Query(ctx, `
		MATCH (s:Row:T_user_sessions {user_id: $user_id})
		SET s.is_revoked = true
		REMOVE s._hash
	`, map[string]any{"user_id": userID})
	if err != nil {
		return fmt.Errorf("failed to revoke user sessions: %w", err)
	}
	return nil
}

var _ UserRepository = (*Neo4jRepository)(nil)
