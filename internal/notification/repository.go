package notification

import (
	"context"
	"errors"
	"sync"
)

// Repository handles persistence operations for notifications and job task history.
type Repository interface {
	CreateNotification(ctx context.Context, n *Notification) error
	GetNotification(ctx context.Context, id string) (*Notification, error)
	UpdateNotification(ctx context.Context, n *Notification) error
	ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error)
	ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error)

	SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error
	GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error)

	CreateJobTask(ctx context.Context, task *JobTask) error
	GetJobTask(ctx context.Context, id string) (*JobTask, error)
	UpdateJobTask(ctx context.Context, task *JobTask) error
}

// MemoryRepository is a thread-safe in-memory repository implementation.
type MemoryRepository struct {
	mu            sync.RWMutex
	notifications map[string]*Notification
	userIndex     map[string][]string // userID -> notification IDs
	deviceTokens  map[string]map[string]*DeviceTokenRegistration // userID -> (token -> reg)
	tasks         map[string]*JobTask
}

func NewMemoryRepository() *MemoryRepository {
	repo := &MemoryRepository{
		notifications: make(map[string]*Notification),
		userIndex:     make(map[string][]string),
		deviceTokens:  make(map[string]map[string]*DeviceTokenRegistration),
		tasks:         make(map[string]*JobTask),
	}
	repo.seedInitialData()
	return repo
}

func (m *MemoryRepository) seedInitialData() {
	m.mu.Lock()
	defer m.mu.Unlock()

	initials := []*Notification{
		{
			ID:          "notif_1001",
			UserID:      "usr_student_101",
			Type:        "push",
			Recipient:   "fcm_token_android_a1b2c3d4e5f6",
			Title:       "🎯 Daily IELTS Practice Ready!",
			Body:        "Your speaking score forecast updated to Band 7.5. Tap to complete today's 5-min drill!",
			Status:      StatusSent,
			RetryCount:  0,
			MaxRetries:  3,
			ScheduledAt: nil,
		},
		{
			ID:          "notif_1002",
			UserID:      "usr_student_102",
			Type:        "email",
			Recipient:   "alice.smith@university.edu",
			Title:       "Essay Evaluation Complete - Task 2 Academic",
			Body:        "Your IELTS Task 2 essay evaluation is ready. Overall Band: 7.0 (Coherence & Cohesion 7.5).",
			Status:      StatusSent,
			RetryCount:  0,
			MaxRetries:  3,
			ScheduledAt: nil,
		},
		{
			ID:          "notif_1003",
			UserID:      "usr_student_103",
			Type:        "push",
			Recipient:   "fcm_token_offline_device_999",
			Title:       "🔥 Daily Streak at Risk!",
			Body:        "Complete your grammar exercise before midnight to keep your 7-day streak active.",
			Status:      StatusFailed,
			RetryCount:  3,
			MaxRetries:  3,
			LastError:   "FCM Push Provider Error: MismatchSenderId / InvalidRegistrationToken",
			ScheduledAt: nil,
		},
		{
			ID:          "notif_1004",
			UserID:      "usr_student_101",
			Type:        "push",
			Recipient:   "fcm_token_android_a1b2c3d4e5f6",
			Title:       "⏱️ Scheduled Reading Practice Countdown",
			Body:        "Your full-length Academic Reading mock exam starts in 30 minutes.",
			Status:      StatusQueued,
			RetryCount:  0,
			MaxRetries:  3,
			ScheduledAt: nil,
		},
	}

	for _, n := range initials {
		cp := *n
		m.notifications[n.ID] = &cp
		m.userIndex[n.UserID] = append(m.userIndex[n.UserID], n.ID)
	}
}

func (m *MemoryRepository) SaveDeviceToken(ctx context.Context, reg *DeviceTokenRegistration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.deviceTokens[reg.UserID] == nil {
		m.deviceTokens[reg.UserID] = make(map[string]*DeviceTokenRegistration)
	}
	cp := *reg
	m.deviceTokens[reg.UserID][reg.DeviceToken] = &cp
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
		return nil, errors.New("notification not found")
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
