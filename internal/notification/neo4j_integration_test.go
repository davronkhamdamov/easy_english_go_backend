package notification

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
// VPS. It removes its own nodes in defer.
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
	userID := "neo4j_it_session_user_" + suffix
	notificationID := "neo4j_it_notification_" + suffix
	jobID := "neo4j_it_job_" + suffix
	token := "neo4j_it_device_" + suffix
	repo := NewNeo4jRepository(db)

	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_, _ = db.Query(cleanupCtx, "MATCH (n:Row:T_notifications {id: $id}) DETACH DELETE n", map[string]any{"id": notificationID})
		_, _ = db.Query(cleanupCtx, "MATCH (d:Row:T_device_token_registrations {user_id: $id}) DETACH DELETE d", map[string]any{"id": userID})
		_, _ = db.Query(cleanupCtx, "MATCH (j:Row:T_notification_job_tasks {id: $id}) DETACH DELETE j", map[string]any{"id": jobID})
	}()

	if err := repo.InitSchema(ctx); err != nil {
		t.Fatalf("InitSchema() error = %v", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	notification := &Notification{
		ID: notificationID, UserID: userID, Type: TypePush, Status: StatusPending,
		Title: "Aura test", Body: "Test body", Recipient: "test-recipient",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := repo.CreateNotification(ctx, notification); err != nil {
		t.Fatalf("CreateNotification() error = %v", err)
	}
	got, err := repo.GetNotification(ctx, notificationID)
	if err != nil {
		t.Fatalf("GetNotification() error = %v", err)
	}
	if got.UserID != userID || got.Title != "Aura test" || got.Status != StatusPending || got.Type != TypePush {
		t.Fatalf("GetNotification() = %+v", got)
	}
	if !got.CreatedAt.Equal(now) {
		t.Fatalf("CreatedAt = %v, want %v", got.CreatedAt, now)
	}
	listed, err := repo.ListUserNotifications(ctx, userID, 10, 0)
	if err != nil || len(listed) != 1 || listed[0].ID != notificationID {
		t.Fatalf("ListUserNotifications() = %+v, %v", listed, err)
	}
	all, err := repo.ListAllNotifications(ctx, 10, 0)
	if err != nil {
		t.Fatalf("ListAllNotifications() error = %v", err)
	}
	found := false
	for _, item := range all {
		if item.ID == notificationID {
			found = true
		}
	}
	if !found {
		t.Fatal("ListAllNotifications() did not return the created notification")
	}

	notification.Status = StatusSent
	sentAt := now.Add(time.Minute)
	notification.SentAt = &sentAt
	notification.UpdatedAt = sentAt
	if err := repo.UpdateNotification(ctx, notification); err != nil {
		t.Fatalf("UpdateNotification() error = %v", err)
	}
	got, err = repo.GetNotification(ctx, notificationID)
	if err != nil || got.Status != StatusSent || got.SentAt == nil || !got.SentAt.Equal(sentAt) {
		t.Fatalf("GetNotification() after update = %+v, %v", got, err)
	}

	registration := &DeviceTokenRegistration{UserID: userID, DeviceToken: token, UpdatedAt: now}
	if err := repo.SaveDeviceToken(ctx, registration); err != nil {
		t.Fatalf("SaveDeviceToken() error = %v", err)
	}
	tokens, err := repo.GetUserDeviceTokens(ctx, userID)
	if err != nil || len(tokens) != 1 || tokens[0].DeviceToken != token || tokens[0].Platform != "android" {
		t.Fatalf("GetUserDeviceTokens() = %+v, %v", tokens, err)
	}
	if err := repo.RemoveDeviceToken(ctx, userID, token); err != nil {
		t.Fatalf("RemoveDeviceToken() error = %v", err)
	}
	tokens, err = repo.GetUserDeviceTokens(ctx, userID)
	if err != nil || len(tokens) != 0 {
		t.Fatalf("GetUserDeviceTokens() after remove = %+v, %v", tokens, err)
	}

	task := &JobTask{
		ID: jobID, Queue: "easy_english_notifications", Type: "notification:push",
		Status: JobStatusPending, Priority: 1, MaxRetries: 3, CreatedAt: now, ExecuteAt: now,
	}
	if err := repo.CreateJobTask(ctx, task); err != nil {
		t.Fatalf("CreateJobTask() error = %v", err)
	}
	storedTask, err := repo.GetJobTask(ctx, jobID)
	if err != nil || storedTask.ID != jobID || storedTask.Status != JobStatusPending || storedTask.MaxRetries != 3 {
		t.Fatalf("GetJobTask() = %+v, %v", storedTask, err)
	}
	storedTask.Status = JobStatusFailed
	storedTask.RetryCount = 1
	storedTask.LastError = "test-error"
	storedTask.ExecuteAt = now.Add(5 * time.Minute)
	if err := repo.UpdateJobTask(ctx, storedTask); err != nil {
		t.Fatalf("UpdateJobTask() error = %v", err)
	}
	storedTask, err = repo.GetJobTask(ctx, jobID)
	if err != nil || storedTask.Status != JobStatusFailed || storedTask.RetryCount != 1 || storedTask.LastError != "test-error" {
		t.Fatalf("GetJobTask() after update = %+v, %v", storedTask, err)
	}

	if err := repo.DeleteAccountNotifications(ctx, userID); err != nil {
		t.Fatalf("DeleteAccountNotifications() error = %v", err)
	}
	if _, err := repo.GetNotification(ctx, notificationID); !errors.Is(err, ErrNotificationNotFound) {
		t.Fatalf("GetNotification() after account cleanup error = %v, want ErrNotificationNotFound", err)
	}
}
