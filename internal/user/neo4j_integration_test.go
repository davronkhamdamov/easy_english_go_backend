package user

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"easy/pkg/database"
)

// TestNeo4jAuraRepositoryRoundTrip is opt-in because it writes temporary rows to
// the Aura database. Run with TEST_NEO4J=1 and the NEO4J_* environment from the
// VPS. It never uses production IDs and always removes its own nodes.
func TestNeo4jAuraRepositoryRoundTrip(t *testing.T) {
	if os.Getenv("TEST_NEO4J") != "1" {
		t.Skip("set TEST_NEO4J=1 to run the opt-in Aura repository round trip")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := database.NewNeo4jDB(ctx, database.DefaultNeo4jConfig())
	if err != nil {
		t.Fatalf("connect to Aura: %v", err)
	}
	defer db.Close(ctx)

	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	id := "neo4j_it_" + suffix
	duplicateID := "neo4j_it_duplicate_" + suffix
	email := id + "@example.invalid"
	sessionID := "neo4j_it_session_" + suffix
	refreshToken := "neo4j_it_refresh_" + suffix
	repo := NewNeo4jRepository(db)

	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = db.Query(cleanupCtx, "MATCH (u:Row:T_users {_key: $key}) DETACH DELETE u", map[string]any{
			"key": database.GraphRowKey("users", id),
		})
		_, _ = db.Query(cleanupCtx, "MATCH (u:Row:T_users {_key: $key}) DETACH DELETE u", map[string]any{
			"key": database.GraphRowKey("users", duplicateID),
		})
		_, _ = db.Query(cleanupCtx, "MATCH (s:Row:T_user_sessions {user_id: $id}) DETACH DELETE s", map[string]any{"id": id})
		_, _ = db.Query(cleanupCtx, "MATCH (d:Row:T_deleted_user_ids {_key: $key}) DETACH DELETE d", map[string]any{
			"key": database.GraphRowKey("deleted_user_ids", id),
		})
	}()

	if err := repo.InitSchema(ctx, false); err != nil {
		t.Fatalf("InitSchema() error = %v", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	account := &User{
		ID: id, Email: email, PasswordHash: "test-hash", FullName: "Aura Test",
		Role: "student", Status: "active", IsActive: true,
		CreatedAt: now, UpdatedAt: now, LastLoginAt: now,
	}
	if err := repo.Create(ctx, account); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if err := repo.Create(ctx, &User{ID: duplicateID, Email: email, PasswordHash: "x", Role: "student"}); !errors.Is(err, ErrEmailAlreadyExists) {
		t.Fatalf("Create() with duplicate email error = %v, want ErrEmailAlreadyExists", err)
	}
	if err := repo.Create(ctx, &User{ID: id, Email: "other-" + email, PasswordHash: "x", Role: "student"}); err == nil {
		t.Fatal("Create() with duplicate ID should fail")
	}

	got, err := repo.GetByID(ctx, id)
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if got.Email != email || got.FullName != "Aura Test" || !got.IsActive || got.PasswordHash != "test-hash" {
		t.Fatalf("GetByID() = %+v", got)
	}
	if !got.CreatedAt.Equal(now) {
		t.Fatalf("CreatedAt = %v, want %v", got.CreatedAt, now)
	}
	byEmail, err := repo.GetByEmail(ctx, email)
	if err != nil || byEmail.ID != id {
		t.Fatalf("GetByEmail() = %+v, %v", byEmail, err)
	}
	listed, err := repo.List(ctx, id, "student", "active")
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	found := false
	for _, user := range listed {
		if user.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatal("List() did not return the created user")
	}

	got.FullName = "Aura Updated"
	got.Bio = "Updated bio"
	if err := repo.Update(ctx, got); err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	got, err = repo.GetByID(ctx, id)
	if err != nil || got.FullName != "Aura Updated" || got.Bio != "Updated bio" {
		t.Fatalf("GetByID() after Update() = %+v, %v", got, err)
	}

	newName := "Aura Edited"
	avatar := &ProfileAvatar{Key: "avatar-" + suffix, URL: "https://example.invalid/a.png", Data: []byte("fake-png")}
	edited, err := repo.EditProfile(ctx, id, &newName, avatar)
	if err != nil {
		t.Fatalf("EditProfile() error = %v", err)
	}
	if edited.FullName != "Aura Edited" || edited.AvatarURL != avatar.URL {
		t.Fatalf("EditProfile() = %+v", edited)
	}
	avatarData, err := repo.GetProfileAvatar(ctx, avatar.Key)
	if err != nil || string(avatarData) != "fake-png" {
		t.Fatalf("GetProfileAvatar() = %q, %v", avatarData, err)
	}

	session := &UserSession{
		ID: sessionID, UserID: id, RefreshToken: refreshToken, UserAgent: "aura-test",
		ClientIP: "127.0.0.1", ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	if err := repo.CreateSession(ctx, session); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	stored, err := repo.GetSessionByRefreshToken(ctx, refreshToken)
	if err != nil || stored.ID != sessionID || stored.UserID != id || stored.IsRevoked {
		t.Fatalf("GetSessionByRefreshToken() = %+v, %v", stored, err)
	}
	if err := repo.RevokeSession(ctx, sessionID); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}
	stored, err = repo.GetSessionByRefreshToken(ctx, refreshToken)
	if err != nil || !stored.IsRevoked {
		t.Fatalf("GetSessionByRefreshToken() after revoke = %+v, %v", stored, err)
	}

	if err := repo.Delete(ctx, id); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := repo.GetByID(ctx, id); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("GetByID() after Delete() error = %v, want ErrUserNotFound", err)
	}
	if _, err := repo.GetSessionByRefreshToken(ctx, refreshToken); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("GetSessionByRefreshToken() after Delete() error = %v, want ErrSessionNotFound", err)
	}
	if err := repo.Create(ctx, &User{ID: id, Email: email, PasswordHash: "x"}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Create() with recently deleted ID error = %v, want ErrUnauthorized", err)
	}
}
