package notification

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"
)

var ErrNotificationNotFound = errors.New("notification not found")

// Repository handles persistence operations for notifications and job task history.
type Repository interface {
	CreateNotification(ctx context.Context, n *Notification) error
	GetNotification(ctx context.Context, id string) (*Notification, error)
	UpdateNotification(ctx context.Context, n *Notification) error
	ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error)
	ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error)

	SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error
	RemoveDeviceToken(ctx context.Context, userID, token string) error
	DeleteAccountNotifications(ctx context.Context, userID string) error
	GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error)

	CreateJobTask(ctx context.Context, task *JobTask) error
	GetJobTask(ctx context.Context, id string) (*JobTask, error)
	UpdateJobTask(ctx context.Context, task *JobTask) error
}

// MemoryRepository is a thread-safe in-memory repository implementation.
type MemoryRepository struct {
	mu            sync.RWMutex
	notifications map[string]*Notification
	userIndex     map[string][]string                            // userID -> notification IDs
	deviceTokens  map[string]map[string]*DeviceTokenRegistration // userID -> (token -> reg)
	tasks         map[string]*JobTask
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		notifications: make(map[string]*Notification),
		userIndex:     make(map[string][]string),
		deviceTokens:  make(map[string]map[string]*DeviceTokenRegistration),
		tasks:         make(map[string]*JobTask),
	}
}

func (m *MemoryRepository) SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, tokens := range m.deviceTokens {
		delete(tokens, reg.DeviceToken)
	}
	if m.deviceTokens[reg.UserID] == nil {
		m.deviceTokens[reg.UserID] = make(map[string]*DeviceTokenRegistration)
	}
	cp := *reg
	m.deviceTokens[reg.UserID][reg.DeviceToken] = &cp
	return nil
}

func (m *MemoryRepository) RemoveDeviceToken(ctx context.Context, userID, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.deviceTokens[userID], token)
	return nil
}

func (m *MemoryRepository) DeleteAccountNotifications(ctx context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.userIndex[userID] {
		delete(m.notifications, id)
	}
	delete(m.userIndex, userID)
	delete(m.deviceTokens, userID)
	return nil
}

func (m *MemoryRepository) GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	tokens, exists := m.deviceTokens[userID]
	if !exists {
		return []*DeviceTokenRegistration{}, nil
	}

	res := make([]*DeviceTokenRegistration, 0, len(tokens))
	for _, reg := range tokens {
		cp := *reg
		res = append(res, &cp)
	}
	return res, nil
}

func (m *MemoryRepository) CreateNotification(ctx context.Context, n *Notification) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.notifications[n.ID]; exists {
		return errors.New("notification already exists")
	}

	// Deep copy
	cp := *n
	m.notifications[n.ID] = &cp
	m.userIndex[n.UserID] = append(m.userIndex[n.UserID], n.ID)
	return nil
}

func (m *MemoryRepository) GetNotification(ctx context.Context, id string) (*Notification, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	n, exists := m.notifications[id]
	if !exists {
		return nil, ErrNotificationNotFound
	}
	cp := *n
	return &cp, nil
}

func (m *MemoryRepository) UpdateNotification(ctx context.Context, n *Notification) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.notifications[n.ID]; !exists {
		return errors.New("notification not found")
	}
	cp := *n
	m.notifications[n.ID] = &cp
	return nil
}

func (m *MemoryRepository) ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ids, exists := m.userIndex[userID]
	if !exists {
		return []*Notification{}, nil
	}

	if offset >= len(ids) {
		return []*Notification{}, nil
	}

	end := offset + limit
	if limit <= 0 || end > len(ids) {
		end = len(ids)
	}

	subIDs := ids[offset:end]
	res := make([]*Notification, 0, len(subIDs))

	// Return in reverse chronological order (newest first)
	for i := len(subIDs) - 1; i >= 0; i-- {
		id := subIDs[i]
		if n, ok := m.notifications[id]; ok {
			cp := *n
			res = append(res, &cp)
		}
	}
	return res, nil
}

func (m *MemoryRepository) ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	res := make([]*Notification, 0, len(m.notifications))
	for _, n := range m.notifications {
		cp := *n
		res = append(res, &cp)
	}
	return res, nil
}

func (m *MemoryRepository) CreateJobTask(ctx context.Context, task *JobTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	cp := *task
	m.tasks[task.ID] = &cp
	return nil
}

func (m *MemoryRepository) GetJobTask(ctx context.Context, id string) (*JobTask, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	task, exists := m.tasks[id]
	if !exists {
		return nil, errors.New("job task not found")
	}
	cp := *task
	return &cp, nil
}

func (m *MemoryRepository) UpdateJobTask(ctx context.Context, task *JobTask) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.tasks[task.ID]; !exists {
		return errors.New("job task not found")
	}
	cp := *task
	m.tasks[task.ID] = &cp
	return nil
}

// NotificationSchemaDDL provides PostgreSQL table DDL statements for notifications, device tokens, and job tasks.
const NotificationSchemaDDL = `
CREATE TABLE IF NOT EXISTS device_token_registrations (
    user_id VARCHAR(64) NOT NULL,
    device_token VARCHAR(512) NOT NULL,
    platform VARCHAR(50) NOT NULL DEFAULT 'android',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, device_token)
);

CREATE INDEX IF NOT EXISTS idx_device_tokens_user_id ON device_token_registrations(user_id);

CREATE TABLE IF NOT EXISTS notifications (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    type VARCHAR(50) NOT NULL DEFAULT 'push',
    recipient VARCHAR(255) NOT NULL,
    title VARCHAR(255) NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    status VARCHAR(50) NOT NULL DEFAULT 'pending',
    sent_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_notifications_user_id ON notifications(user_id);

CREATE TABLE IF NOT EXISTS notification_job_tasks (
    id VARCHAR(64) PRIMARY KEY,
    queue VARCHAR(64) NOT NULL DEFAULT 'default',
    type VARCHAR(50) NOT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'pending',
    priority INT NOT NULL DEFAULT 0,
    retry_count INT NOT NULL DEFAULT 0,
    max_retries INT NOT NULL DEFAULT 3,
    last_error TEXT NOT NULL DEFAULT '',
    execute_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);
`

// PostgresRepository implements Repository using PostgreSQL database connection.
type PostgresRepository struct {
	db *sql.DB
}

// NewPostgresRepository initializes a new PostgreSQL notification repository.
func NewPostgresRepository(db *sql.DB) *PostgresRepository {
	return &PostgresRepository{db: db}
}

// InitSchema initializes database tables, indexes, and schema migrations for notification domain.
func (p *PostgresRepository) InitSchema(ctx context.Context) error {
	if _, err := p.db.ExecContext(ctx, NotificationSchemaDDL); err != nil {
		return err
	}
	// Keep the most recent owner of each existing token before enforcing uniqueness.
	if _, err := p.db.ExecContext(ctx, `
        DELETE FROM device_token_registrations AS old
        USING device_token_registrations AS recent
        WHERE old.device_token = recent.device_token
          AND (old.updated_at, old.user_id) < (recent.updated_at, recent.user_id);
        CREATE UNIQUE INDEX IF NOT EXISTS idx_device_tokens_unique
            ON device_token_registrations (device_token);
    `); err != nil {
		return err
	}
	migrations := []string{
		"ALTER TABLE notifications ADD COLUMN IF NOT EXISTS type VARCHAR(50) NOT NULL DEFAULT 'push'",
		"ALTER TABLE notifications ADD COLUMN IF NOT EXISTS title VARCHAR(255) NOT NULL DEFAULT ''",
		"ALTER TABLE notifications ADD COLUMN IF NOT EXISTS body TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE notifications ADD COLUMN IF NOT EXISTS last_error TEXT NOT NULL DEFAULT ''",
		"DO $$ BEGIN ALTER TABLE notifications ALTER COLUMN channel DROP NOT NULL; EXCEPTION WHEN undefined_column THEN END $$;",
		"DO $$ BEGIN ALTER TABLE notifications ALTER COLUMN subject DROP NOT NULL; EXCEPTION WHEN undefined_column THEN END $$;",
		"DO $$ BEGIN ALTER TABLE notifications ALTER COLUMN content DROP NOT NULL; EXCEPTION WHEN undefined_column THEN END $$;",
		"DO $$ BEGIN ALTER TABLE notifications ALTER COLUMN error_message DROP NOT NULL; EXCEPTION WHEN undefined_column THEN END $$;",
	}
	for _, m := range migrations {
		_, _ = p.db.ExecContext(ctx, m)
	}
	return nil
}

func (p *PostgresRepository) SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error {
	query := `
		INSERT INTO device_token_registrations (user_id, device_token, platform, updated_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (device_token) DO UPDATE
		SET user_id = EXCLUDED.user_id, platform = EXCLUDED.platform, updated_at = EXCLUDED.updated_at
	`
	now := reg.UpdatedAt
	if now.IsZero() {
		now = time.Now()
	}
	platform := reg.Platform
	if platform == "" {
		platform = "android"
	}
	_, err := p.db.ExecContext(ctx, query, reg.UserID, reg.DeviceToken, platform, now)
	return err
}

func (p *PostgresRepository) RemoveDeviceToken(ctx context.Context, userID, token string) error {
	_, err := p.db.ExecContext(ctx, "DELETE FROM device_token_registrations WHERE user_id = $1 AND device_token = $2", userID, token)
	return err
}

func (p *PostgresRepository) DeleteAccountNotifications(ctx context.Context, userID string) error {
	_, err := p.db.ExecContext(ctx, `
        WITH deleted_devices AS (
            DELETE FROM device_token_registrations WHERE user_id = $1
        )
        DELETE FROM notifications WHERE user_id = $1
    `, userID)
	return err
}

func (p *PostgresRepository) GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error) {
	query := `
		SELECT user_id, device_token, platform, updated_at
		FROM device_token_registrations
		WHERE user_id = $1
		ORDER BY updated_at DESC
	`
	rows, err := p.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []*DeviceTokenRegistration
	for rows.Next() {
		var reg DeviceTokenRegistration
		if err := rows.Scan(&reg.UserID, &reg.DeviceToken, &reg.Platform, &reg.UpdatedAt); err != nil {
			return nil, err
		}
		tokens = append(tokens, &reg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if tokens == nil {
		tokens = []*DeviceTokenRegistration{}
	}
	return tokens, nil
}

func (p *PostgresRepository) CreateNotification(ctx context.Context, n *Notification) error {
	query := `
		INSERT INTO notifications (id, user_id, type, recipient, title, body, status, sent_at, last_error, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`
	_, err := p.db.ExecContext(ctx, query, n.ID, n.UserID, n.Type, n.Recipient, n.Title, n.Body, n.Status, n.SentAt, n.LastError, n.CreatedAt, n.UpdatedAt)
	return err
}

func (p *PostgresRepository) GetNotification(ctx context.Context, id string) (*Notification, error) {
	query := `
		SELECT id, user_id, type, recipient, title, body, status, sent_at, last_error, created_at, updated_at
		FROM notifications
		WHERE id = $1
	`
	var n Notification
	err := p.db.QueryRowContext(ctx, query, id).Scan(
		&n.ID, &n.UserID, &n.Type, &n.Recipient, &n.Title, &n.Body, &n.Status, &n.SentAt, &n.LastError, &n.CreatedAt, &n.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotificationNotFound
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (p *PostgresRepository) UpdateNotification(ctx context.Context, n *Notification) error {
	query := `
		UPDATE notifications
		SET status = $1, sent_at = $2, last_error = $3, updated_at = $4
		WHERE id = $5
	`
	res, err := p.db.ExecContext(ctx, query, n.Status, n.SentAt, n.LastError, n.UpdatedAt, n.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return errors.New("notification not found")
	}
	return nil
}

func (p *PostgresRepository) ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error) {
	query := `
		SELECT id, user_id, type, recipient, title, body, status, sent_at, last_error, created_at, updated_at
		FROM notifications
		WHERE user_id = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := p.db.QueryContext(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notifs []*Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Recipient, &n.Title, &n.Body, &n.Status, &n.SentAt, &n.LastError, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		notifs = append(notifs, &n)
	}
	if notifs == nil {
		notifs = []*Notification{}
	}
	return notifs, nil
}

func (p *PostgresRepository) ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error) {
	query := `
		SELECT id, user_id, type, recipient, title, body, status, sent_at, last_error, created_at, updated_at
		FROM notifications
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`
	rows, err := p.db.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notifs []*Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.UserID, &n.Type, &n.Recipient, &n.Title, &n.Body, &n.Status, &n.SentAt, &n.LastError, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		notifs = append(notifs, &n)
	}
	if notifs == nil {
		notifs = []*Notification{}
	}
	return notifs, nil
}

func (p *PostgresRepository) CreateJobTask(ctx context.Context, task *JobTask) error {
	query := `
		INSERT INTO notification_job_tasks (id, queue, type, status, priority, retry_count, max_retries, last_error, execute_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	_, err := p.db.ExecContext(ctx, query, task.ID, task.Queue, task.Type, task.Status, task.Priority, task.RetryCount, task.MaxRetries, task.LastError, task.ExecuteAt, task.CreatedAt)
	return err
}

func (p *PostgresRepository) GetJobTask(ctx context.Context, id string) (*JobTask, error) {
	query := `
		SELECT id, queue, type, status, priority, retry_count, max_retries, last_error, execute_at, created_at
		FROM notification_job_tasks
		WHERE id = $1
	`
	var t JobTask
	err := p.db.QueryRowContext(ctx, query, id).Scan(
		&t.ID, &t.Queue, &t.Type, &t.Status, &t.Priority, &t.RetryCount, &t.MaxRetries, &t.LastError, &t.ExecuteAt, &t.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("job task not found")
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (p *PostgresRepository) UpdateJobTask(ctx context.Context, task *JobTask) error {
	query := `
		UPDATE notification_job_tasks
		SET status = $1, retry_count = $2, last_error = $3, execute_at = $4
		WHERE id = $5
	`
	res, err := p.db.ExecContext(ctx, query, task.Status, task.RetryCount, task.LastError, task.ExecuteAt, task.ID)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return errors.New("job task not found")
	}
	return nil
}
