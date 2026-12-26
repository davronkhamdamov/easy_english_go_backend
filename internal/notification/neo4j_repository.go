package notification

import (
	"context"
	"errors"
	"fmt"
	"time"

	"easy/pkg/database"
)

var notificationNeo4jSchema = []string{
	"CREATE CONSTRAINT row_key IF NOT EXISTS FOR (n:Row) REQUIRE n._key IS UNIQUE",
	"CREATE INDEX row_table IF NOT EXISTS FOR (n:Row) ON (n._table)",
	"CREATE CONSTRAINT device_tokens_token_unique IF NOT EXISTS FOR (n:T_device_token_registrations) REQUIRE n.device_token IS UNIQUE",
	"CREATE INDEX notifications_user_id IF NOT EXISTS FOR (n:T_notifications) ON (n.user_id)",
	"CREATE INDEX notifications_created_at IF NOT EXISTS FOR (n:T_notifications) ON (n.created_at)",
	"CREATE INDEX job_tasks_status IF NOT EXISTS FOR (n:T_notification_job_tasks) ON (n.status)",
}

// Neo4jRepository implements Repository against the Aura row graph written by
// scripts/neo4j_migrate.py. The PostgreSQL and memory implementations remain
// available for local development and fallback behavior.
type Neo4jRepository struct {
	graph database.GraphQuerier
}

// NewNeo4jRepository wraps the gateway's Aura connection.
func NewNeo4jRepository(graph database.GraphQuerier) *Neo4jRepository {
	return &Neo4jRepository{graph: graph}
}

// InitSchema creates graph constraints/indexes for notification persistence.
func (p *Neo4jRepository) InitSchema(ctx context.Context) error {
	for _, statement := range notificationNeo4jSchema {
		if _, err := p.graph.Query(ctx, statement, nil); err != nil {
			return fmt.Errorf("initialize Neo4j notification schema: %w", err)
		}
	}
	return nil
}

func notificationFromGraph(record map[string]any) *Notification {
	return &Notification{
		ID:        database.GraphValueString(record["id"]),
		UserID:    database.GraphValueString(record["user_id"]),
		Type:      NotificationType(database.GraphValueString(record["type"])),
		Status:    NotificationStatus(database.GraphValueString(record["status"])),
		Title:     database.GraphValueString(record["title"]),
		Body:      database.GraphValueString(record["body"]),
		Recipient: database.GraphValueString(record["recipient"]),
		LastError: database.GraphValueString(record["last_error"]),
		CreatedAt: database.ParseGraphTime(record["created_at"]),
		UpdatedAt: database.ParseGraphTime(record["updated_at"]),
		SentAt:    database.GraphTimePtr(record["sent_at"]),
	}
}

func deviceTokenFromGraph(record map[string]any) *DeviceTokenRegistration {
	return &DeviceTokenRegistration{
		UserID:      database.GraphValueString(record["user_id"]),
		DeviceToken: database.GraphValueString(record["device_token"]),
		Platform:    database.GraphValueString(record["platform"]),
		UpdatedAt:   database.ParseGraphTime(record["updated_at"]),
	}
}

func jobTaskFromGraph(record map[string]any) *JobTask {
	return &JobTask{
		ID:         database.GraphValueString(record["id"]),
		Queue:      database.GraphValueString(record["queue"]),
		Type:       database.GraphValueString(record["type"]),
		Status:     JobStatus(database.GraphValueString(record["status"])),
		Priority:   database.GraphValueInt(record["priority"]),
		RetryCount: database.GraphValueInt(record["retry_count"]),
		MaxRetries: database.GraphValueInt(record["max_retries"]),
		LastError:  database.GraphValueString(record["last_error"]),
		CreatedAt:  database.ParseGraphTime(record["created_at"]),
		ExecuteAt:  database.ParseGraphTime(record["execute_at"]),
	}
}

func notificationListFromGraph(rows []map[string]any) []*Notification {
	notifications := make([]*Notification, 0, len(rows))
	for _, row := range rows {
		if record, ok := row["notification"].(map[string]any); ok {
			notifications = append(notifications, notificationFromGraph(record))
		}
	}
	return notifications
}

// SaveDeviceToken upserts by device token. A token that moves to another user
// gets a new composite node key, matching the PostgreSQL upsert behavior.
func (p *Neo4jRepository) SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error {
	now := reg.UpdatedAt
	if now.IsZero() {
		now = time.Now()
	}
	platform := reg.Platform
	if platform == "" {
		platform = "android"
	}
	props, err := database.GraphRowProperties(
		"device_token_registrations",
		[]string{"user_id", "device_token"},
		map[string]any{
			"user_id":      reg.UserID,
			"device_token": reg.DeviceToken,
			"platform":     platform,
			"updated_at":   database.FormatGraphTime(now),
		},
	)
	if err != nil {
		return err
	}
	_, err = p.graph.Query(ctx, `
		MERGE (d:Row:T_device_token_registrations {device_token: $device_token})
		SET d = $props
	`, map[string]any{"device_token": reg.DeviceToken, "props": props})
	return err
}

// RemoveDeviceToken removes a token registration for one user.
func (p *Neo4jRepository) RemoveDeviceToken(ctx context.Context, userID, token string) error {
	_, err := p.graph.Query(ctx, `
		MATCH (d:Row:T_device_token_registrations {user_id: $user_id, device_token: $token})
		DETACH DELETE d
	`, map[string]any{"user_id": userID, "token": token})
	return err
}

// DeleteAccountNotifications removes a user's tokens and notification records.
func (p *Neo4jRepository) DeleteAccountNotifications(ctx context.Context, userID string) error {
	if _, err := p.graph.Query(ctx, `
		MATCH (d:Row:T_device_token_registrations {user_id: $user_id})
		DETACH DELETE d
	`, map[string]any{"user_id": userID}); err != nil {
		return err
	}
	_, err := p.graph.Query(ctx, `
		MATCH (n:Row:T_notifications {user_id: $user_id})
		DETACH DELETE n
	`, map[string]any{"user_id": userID})
	return err
}

// GetUserDeviceTokens returns a user's tokens, newest first.
func (p *Neo4jRepository) GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error) {
	rows, err := p.graph.Query(ctx, `
		MATCH (d:Row:T_device_token_registrations {user_id: $user_id})
		RETURN properties(d) AS token
		ORDER BY d.updated_at DESC
	`, map[string]any{"user_id": userID})
	if err != nil {
		return nil, err
	}
	tokens := make([]*DeviceTokenRegistration, 0, len(rows))
	for _, row := range rows {
		if record, ok := row["token"].(map[string]any); ok {
			tokens = append(tokens, deviceTokenFromGraph(record))
		}
	}
	return tokens, nil
}

// CreateNotification inserts a notification record.
func (p *Neo4jRepository) CreateNotification(ctx context.Context, n *Notification) error {
	props, err := database.GraphRowProperties(
		"notifications",
		[]string{"id"},
		map[string]any{
			"id":         n.ID,
			"user_id":    n.UserID,
			"type":       string(n.Type),
			"recipient":  n.Recipient,
			"title":      n.Title,
			"body":       n.Body,
			"status":     string(n.Status),
			"sent_at":    database.GraphTimeOrNil(n.SentAt),
			"last_error": n.LastError,
			"created_at": database.FormatGraphTime(n.CreatedAt),
			"updated_at": database.FormatGraphTime(n.UpdatedAt),
		},
	)
	if err != nil {
		return err
	}
	_, err = p.graph.Query(ctx, `
		CREATE (n:Row:T_notifications)
		SET n = $props
	`, map[string]any{"props": props})
	return err
}

// GetNotification fetches a notification by ID.
func (p *Neo4jRepository) GetNotification(ctx context.Context, id string) (*Notification, error) {
	rows, err := p.graph.Query(ctx, `
		MATCH (n:Row:T_notifications {_key: $key})
		RETURN properties(n) AS notification
	`, map[string]any{"key": database.GraphRowKey("notifications", id)})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotificationNotFound
	}
	record, ok := rows[0]["notification"].(map[string]any)
	if !ok {
		return nil, ErrNotificationNotFound
	}
	return notificationFromGraph(record), nil
}

// UpdateNotification updates status, sent time, and error text.
func (p *Neo4jRepository) UpdateNotification(ctx context.Context, n *Notification) error {
	rows, err := p.graph.Query(ctx, `
		MATCH (n:Row:T_notifications {_key: $key})
		SET n.status = $status,
		    n.sent_at = $sent_at,
		    n.last_error = $last_error,
		    n.updated_at = $updated_at
		REMOVE n._hash
		RETURN count(n) AS matched
	`, map[string]any{
		"key":        database.GraphRowKey("notifications", n.ID),
		"status":     string(n.Status),
		"sent_at":    database.GraphTimeOrNil(n.SentAt),
		"last_error": n.LastError,
		"updated_at": database.FormatGraphTime(n.UpdatedAt),
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["matched"]) == 0 {
		return errors.New("notification not found")
	}
	return nil
}

// ListUserNotifications returns a user's notifications, newest first.
func (p *Neo4jRepository) ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error) {
	if offset < 0 {
		offset = 0
	}
	query := `
		MATCH (n:Row:T_notifications {user_id: $user_id})
		RETURN properties(n) AS notification
		ORDER BY n.created_at DESC
		SKIP $offset`
	params := map[string]any{"user_id": userID, "offset": offset}
	if limit > 0 {
		query += " LIMIT $limit"
		params["limit"] = limit
	}
	rows, err := p.graph.Query(ctx, query, params)
	if err != nil {
		return nil, err
	}
	return notificationListFromGraph(rows), nil
}

// ListAllNotifications returns notifications across all users, newest first.
func (p *Neo4jRepository) ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error) {
	if offset < 0 {
		offset = 0
	}
	query := `
		MATCH (n:Row:T_notifications)
		RETURN properties(n) AS notification
		ORDER BY n.created_at DESC
		SKIP $offset`
	params := map[string]any{"offset": offset}
	if limit > 0 {
		query += " LIMIT $limit"
		params["limit"] = limit
	}
	rows, err := p.graph.Query(ctx, query, params)
	if err != nil {
		return nil, err
	}
	return notificationListFromGraph(rows), nil
}

// CreateJobTask inserts a notification job record.
func (p *Neo4jRepository) CreateJobTask(ctx context.Context, task *JobTask) error {
	props, err := database.GraphRowProperties(
		"notification_job_tasks",
		[]string{"id"},
		map[string]any{
			"id":          task.ID,
			"queue":       task.Queue,
			"type":        task.Type,
			"status":      string(task.Status),
			"priority":    task.Priority,
			"retry_count": task.RetryCount,
			"max_retries": task.MaxRetries,
			"last_error":  task.LastError,
			"execute_at":  database.FormatGraphTime(task.ExecuteAt),
			"created_at":  database.FormatGraphTime(task.CreatedAt),
		},
	)
	if err != nil {
		return err
	}
	_, err = p.graph.Query(ctx, `
		CREATE (n:Row:T_notification_job_tasks)
		SET n = $props
	`, map[string]any{"props": props})
	return err
}

// GetJobTask fetches a notification job by ID.
func (p *Neo4jRepository) GetJobTask(ctx context.Context, id string) (*JobTask, error) {
	rows, err := p.graph.Query(ctx, `
		MATCH (n:Row:T_notification_job_tasks {_key: $key})
		RETURN properties(n) AS task
	`, map[string]any{"key": database.GraphRowKey("notification_job_tasks", id)})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, errors.New("job task not found")
	}
	record, ok := rows[0]["task"].(map[string]any)
	if !ok {
		return nil, errors.New("job task not found")
	}
	return jobTaskFromGraph(record), nil
}

// UpdateJobTask updates retry and scheduling fields.
func (p *Neo4jRepository) UpdateJobTask(ctx context.Context, task *JobTask) error {
	rows, err := p.graph.Query(ctx, `
		MATCH (n:Row:T_notification_job_tasks {_key: $key})
		SET n.status = $status,
		    n.retry_count = $retry_count,
		    n.last_error = $last_error,
		    n.execute_at = $execute_at
		REMOVE n._hash
		RETURN count(n) AS matched
	`, map[string]any{
		"key":         database.GraphRowKey("notification_job_tasks", task.ID),
		"status":      string(task.Status),
		"retry_count": task.RetryCount,
		"last_error":  task.LastError,
		"execute_at":  database.FormatGraphTime(task.ExecuteAt),
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 || database.GraphValueInt(rows[0]["matched"]) == 0 {
		return errors.New("job task not found")
	}
	return nil
}

var _ Repository = (*Neo4jRepository)(nil)
