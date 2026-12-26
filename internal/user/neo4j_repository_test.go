package user

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"easy/pkg/database"
)

type graphCall struct {
	query  string
	params map[string]any
}

type fakeGraph struct {
	calls   []graphCall
	respond func(query string, params map[string]any) ([]map[string]any, error)
}

func (f *fakeGraph) Query(_ context.Context, query string, params map[string]any) ([]map[string]any, error) {
	f.calls = append(f.calls, graphCall{query: query, params: params})
	if f.respond == nil {
		return nil, nil
	}
	return f.respond(query, params)
}

func TestUserFromGraphMapsStoredProperties(t *testing.T) {
	created := "2026-12-25T11:18:00.000000Z"
	record := map[string]any{
		"id":               "u1",
		"email":            "a@example.com",
		"password_hash":    "hash",
		"firebase_subject": "firebase-1",
		"full_name":        "Ada",
		"bio":              "Learner",
		"avatar_url":       "https://example.com/a.png",
		"role":             "student",
		"status":           "active",
		"is_active":        true,
		"created_at":       created,
		"updated_at":       created,
		"last_login_at":    created,
	}

	got := userFromGraph(record)
	if got.ID != "u1" || got.Email != "a@example.com" || got.PasswordHash != "hash" ||
		got.FirebaseSubject != "firebase-1" || got.FullName != "Ada" || got.Role != "student" ||
		got.Status != "active" || !got.IsActive {
		t.Fatalf("userFromGraph() mapped unexpected fields: %+v", got)
	}
	if got.CreatedAt != got.UpdatedAt || got.CreatedAt != got.LastLoginAt || got.CreatedAt.IsZero() {
		t.Fatalf("userFromGraph() timestamps = %v / %v / %v", got.CreatedAt, got.UpdatedAt, got.LastLoginAt)
	}
}

func TestNeo4jCreateRejectsReservedDeletedID(t *testing.T) {
	graph := &fakeGraph{respond: func(query string, _ map[string]any) ([]map[string]any, error) {
		if strings.Contains(query, "T_deleted_user_ids") {
			return []map[string]any{{"count": int64(1)}}, nil
		}
		t.Fatalf("unexpected query after reserved ID: %s", query)
		return nil, nil
	}}
	repo := NewNeo4jRepository(graph)

	err := repo.Create(context.Background(), &User{ID: "u1", Email: "a@example.com"})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("Create() error = %v, want ErrUnauthorized", err)
	}
	if len(graph.calls) != 1 {
		t.Fatalf("Create() made %d queries, want 1", len(graph.calls))
	}
}

func TestNeo4jCreateRejectsExistingEmail(t *testing.T) {
	graph := &fakeGraph{respond: func(query string, _ map[string]any) ([]map[string]any, error) {
		switch {
		case strings.Contains(query, "T_deleted_user_ids"):
			return []map[string]any{{"count": int64(0)}}, nil
		case strings.Contains(query, "T_users {email"):
			return []map[string]any{{"count": int64(1)}}, nil
		default:
			t.Fatalf("unexpected query after duplicate email: %s", query)
			return nil, nil
		}
	}}
	repo := NewNeo4jRepository(graph)

	err := repo.Create(context.Background(), &User{ID: "u1", Email: "a@example.com"})
	if !errors.Is(err, ErrEmailAlreadyExists) {
		t.Fatalf("Create() error = %v, want ErrEmailAlreadyExists", err)
	}
}

func TestNeo4jCreateStoresRowMetadataAndDefaults(t *testing.T) {
	now := time.Now().UTC()
	graph := &fakeGraph{respond: func(query string, _ map[string]any) ([]map[string]any, error) {
		switch {
		case strings.Contains(query, "T_deleted_user_ids"), strings.Contains(query, "T_users {email"):
			return []map[string]any{{"count": int64(0)}}, nil
		default:
			return nil, nil
		}
	}}
	repo := NewNeo4jRepository(graph)
	account := &User{
		ID: "u1", Email: "a@example.com", PasswordHash: "hash", FullName: "Ada",
		Role: "student", IsActive: true, CreatedAt: now, UpdatedAt: now, LastLoginAt: now,
	}

	if err := repo.Create(context.Background(), account); err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(graph.calls) != 3 {
		t.Fatalf("Create() made %d queries, want 3", len(graph.calls))
	}
	create := graph.calls[2]
	props, ok := create.params["props"].(map[string]any)
	if !ok {
		t.Fatalf("Create() props parameter type = %T", create.params["props"])
	}
	if props["_key"] != `users:["u1"]` || props["_table"] != "users" || props["_pk"] != `{"id":"u1"}` {
		t.Fatalf("Create() graph metadata = %#v", props)
	}
	if props["status"] != "active" {
		t.Fatalf("Create() default status = %v, want active", props["status"])
	}
	if props["created_at"] != database.FormatGraphTime(now) {
		t.Fatalf("Create() created_at = %v, want canonical UTC", props["created_at"])
	}
}

func TestNeo4jGetByIDNotFoundAndMapped(t *testing.T) {
	empty := NewNeo4jRepository(&fakeGraph{})
	if _, err := empty.GetByID(context.Background(), "missing"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("GetByID() error = %v, want ErrUserNotFound", err)
	}

	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"user": map[string]any{
			"id": "u1", "email": "a@example.com", "full_name": "Ada",
			"is_active": true, "status": "active",
		}}}, nil
	}}
	account, err := NewNeo4jRepository(graph).GetByID(context.Background(), "u1")
	if err != nil {
		t.Fatalf("GetByID() error = %v", err)
	}
	if account.ID != "u1" || account.Email != "a@example.com" || !account.IsActive {
		t.Fatalf("GetByID() = %+v", account)
	}
}

func TestNeo4jDeleteNotFoundDoesNotReportSuccess(t *testing.T) {
	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"deleted": int64(0)}}, nil
	}}
	err := NewNeo4jRepository(graph).Delete(context.Background(), "missing")
	if !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("Delete() error = %v, want ErrUserNotFound", err)
	}
	params := graph.calls[0].params
	if params["user_key"] != `users:["missing"]` || params["marker_key"] != `deleted_user_ids:["missing"]` {
		t.Fatalf("Delete() metadata params = %#v", params)
	}
}

func TestNeo4jSessionMappingAndRevocation(t *testing.T) {
	created := "2026-12-25T11:18:00.000000Z"
	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"session": map[string]any{
			"id": "s1", "user_id": "u1", "refresh_token": "refresh",
			"user_agent": "agent", "client_ip": "127.0.0.1", "is_revoked": false,
			"expires_at": created, "created_at": created,
		}}}, nil
	}}
	repo := NewNeo4jRepository(graph)
	session, err := repo.GetSessionByRefreshToken(context.Background(), "refresh")
	if err != nil {
		t.Fatalf("GetSessionByRefreshToken() error = %v", err)
	}
	if session.ID != "s1" || session.UserID != "u1" || session.RefreshToken != "refresh" || session.IsRevoked {
		t.Fatalf("session mapping = %+v", session)
	}

	if err := repo.RevokeSession(context.Background(), "s1"); err != nil {
		t.Fatalf("RevokeSession() error = %v", err)
	}
	last := graph.calls[len(graph.calls)-1]
	if last.params["key"] != `user_sessions:["s1"]` {
		t.Fatalf("RevokeSession() key = %v", last.params["key"])
	}
}

func TestNeo4jCreateSessionRequiresUserAndLinksForeignKey(t *testing.T) {
	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"created": int64(1)}}, nil
	}}
	repo := NewNeo4jRepository(graph)
	now := time.Now().UTC()
	session := &UserSession{
		ID: "s1", UserID: "u1", RefreshToken: "refresh", ExpiresAt: now, CreatedAt: now,
	}
	if err := repo.CreateSession(context.Background(), session); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	call := graph.calls[0]
	if !strings.Contains(call.query, "MATCH (u:Row:T_users {_key: $user_key})") ||
		!strings.Contains(call.query, "[:FK {column: 'user_id'") {
		t.Fatalf("CreateSession() must require and link the user: %s", call.query)
	}
	if call.params["user_key"] != `users:["u1"]` {
		t.Fatalf("CreateSession() user_key = %v", call.params["user_key"])
	}
	props := call.params["props"].(map[string]any)
	if props["_key"] != `user_sessions:["s1"]` || props["_table"] != "user_sessions" {
		t.Fatalf("CreateSession() props = %#v", props)
	}

	missing := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"created": int64(0)}}, nil
	}}
	err := NewNeo4jRepository(missing).CreateSession(context.Background(), session)
	if err == nil || !strings.Contains(err.Error(), "user not found") {
		t.Fatalf("CreateSession() missing user error = %v", err)
	}
}
