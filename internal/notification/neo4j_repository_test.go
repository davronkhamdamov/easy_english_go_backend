package notification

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

func TestNeo4jNotificationMappingUsesAllPersistedFields(t *testing.T) {
	created := "2026-12-25T11:18:00.000000Z"
	sent := "2026-12-25T11:19:00.000000Z"
	record := map[string]any{
		"id": "n1", "user_id": "u1", "type": "push", "status": "sent",
		"title": "Title", "body": "Body", "recipient": "device-token",
		"last_error": "", "created_at": created, "updated_at": created, "sent_at": sent,
	}
	got := notificationFromGraph(record)
	if got.ID != "n1" || got.UserID != "u1" || got.Type != TypePush || got.Status != StatusSent {
		t.Fatalf("notification mapping = %+v", got)
	}
	if got.Title != "Title" || got.Body != "Body" || got.Recipient != "device-token" {
		t.Fatalf("notification text mapping = %+v", got)
	}
	if got.SentAt == nil || got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("notification timestamps = %+v", got)
	}
	if got.SentAt.Format(time.RFC3339) != "2026-12-25T11:19:00Z" {
		t.Fatalf("SentAt = %v", got.SentAt)
	}
}

func TestNeo4jSaveDeviceTokenDefaultsPlatformAndUsesCompositeKey(t *testing.T) {
	graph := &fakeGraph{}
	repo := NewNeo4jRepository(graph)
	now := time.Date(2026, 12, 25, 11, 18, 0, 0, time.UTC)
	reg := &DeviceTokenRegistration{UserID: "u1", DeviceToken: "token-1", UpdatedAt: now}

	if err := repo.SaveDeviceToken(context.Background(), reg); err != nil {
		t.Fatalf("SaveDeviceToken() error = %v", err)
	}
	if len(graph.calls) != 1 {
		t.Fatalf("SaveDeviceToken() made %d queries, want 1", len(graph.calls))
	}
	props := graph.calls[0].params["props"].(map[string]any)
	if props["_key"] != `device_token_registrations:["u1","token-1"]` {
		t.Fatalf("_key = %v", props["_key"])
	}
	if props["platform"] != "android" {
		t.Fatalf("default platform = %v, want android", props["platform"])
	}
	if graph.calls[0].params["device_token"] != "token-1" {
		t.Fatalf("device_token merge parameter = %v", graph.calls[0].params["device_token"])
	}
}

func TestNeo4jGetNotificationNotFound(t *testing.T) {
	repo := NewNeo4jRepository(&fakeGraph{})
	_, err := repo.GetNotification(context.Background(), "missing")
	if !errors.Is(err, ErrNotificationNotFound) {
		t.Fatalf("GetNotification() error = %v, want ErrNotificationNotFound", err)
	}
}

func TestNeo4jUpdateNotificationNotFound(t *testing.T) {
	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"matched": int64(0)}}, nil
	}}
	repo := NewNeo4jRepository(graph)
	err := repo.UpdateNotification(context.Background(), &Notification{ID: "missing", UpdatedAt: time.Now()})
	if err == nil || err.Error() != "notification not found" {
		t.Fatalf("UpdateNotification() error = %v", err)
	}
}

func TestNeo4jListNotificationsOrdersAndPaginates(t *testing.T) {
	graph := &fakeGraph{respond: func(string, map[string]any) ([]map[string]any, error) {
		return []map[string]any{{"notification": map[string]any{
			"id": "n1", "user_id": "u1", "type": "push", "status": "sent",
		}}}, nil
	}}
	repo := NewNeo4jRepository(graph)
	items, err := repo.ListUserNotifications(context.Background(), "u1", 10, 5)
	if err != nil {
		t.Fatalf("ListUserNotifications() error = %v", err)
	}
	if len(items) != 1 || items[0].ID != "n1" {
		t.Fatalf("ListUserNotifications() = %+v", items)
	}
	query := graph.calls[0].query
	for _, fragment := range []string{"ORDER BY n.created_at DESC", "SKIP $offset", "LIMIT $limit"} {
		if !strings.Contains(query, fragment) {
			t.Fatalf("query missing %q: %s", fragment, query)
		}
	}
	if graph.calls[0].params["offset"] != 5 || graph.calls[0].params["limit"] != 10 {
		t.Fatalf("pagination params = %#v", graph.calls[0].params)
	}

	graph.calls = nil
	if _, err := repo.ListAllNotifications(context.Background(), 0, -1); err != nil {
		t.Fatalf("ListAllNotifications() error = %v", err)
	}
	query = graph.calls[0].query
	if strings.Contains(query, "LIMIT") {
		t.Fatalf("unbounded limit should omit LIMIT: %s", query)
	}
	if graph.calls[0].params["offset"] != 0 {
		t.Fatalf("negative offset = %v, want 0", graph.calls[0].params["offset"])
	}
}

func TestNeo4jCreateNotificationStoresPersistedFieldsOnly(t *testing.T) {
	graph := &fakeGraph{}
	repo := NewNeo4jRepository(graph)
	now := time.Date(2026, 12, 25, 11, 18, 0, 0, time.UTC)
	n := &Notification{
		ID: "n1", UserID: "u1", Type: TypePush, Status: StatusPending,
		Title: "Title", Body: "Body", Recipient: "token", CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateNotification(context.Background(), n); err != nil {
		t.Fatalf("CreateNotification() error = %v", err)
	}
	props := graph.calls[0].params["props"].(map[string]any)
	if props["_key"] != `notifications:["n1"]` || props["type"] != "push" || props["status"] != "pending" {
		t.Fatalf("notification props = %#v", props)
	}
	if _, exists := props["scheduled_at"]; exists {
		t.Fatalf("scheduled_at is not a PostgreSQL notification column: %#v", props)
	}
	if _, exists := props["sent_at"]; exists {
		t.Fatalf("nil sent_at should be omitted: %#v", props)
	}
	if props["created_at"] != database.FormatGraphTime(now) {
		t.Fatalf("created_at = %v, want canonical UTC", props["created_at"])
	}
}

func TestNeo4jJobTaskMappingUsesPersistedFields(t *testing.T) {
	created := "2026-12-25T11:18:00.000000Z"
	record := map[string]any{
		"id": "j1", "queue": "easy_english_notifications", "type": "notification:push",
		"status": "pending", "priority": int64(2), "retry_count": int64(1), "max_retries": int64(3),
		"last_error": "", "execute_at": created, "created_at": created,
	}
	got := jobTaskFromGraph(record)
	if got.ID != "j1" || got.Queue != "easy_english_notifications" || got.Type != "notification:push" {
		t.Fatalf("job mapping = %+v", got)
	}
	if got.Status != JobStatusPending || got.Priority != 2 || got.RetryCount != 1 || got.MaxRetries != 3 {
		t.Fatalf("job fields = %+v", got)
	}
	if got.ExecuteAt.IsZero() || got.CreatedAt.IsZero() {
		t.Fatalf("job timestamps = %+v", got)
	}
}
