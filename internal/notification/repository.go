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

	CreateJobTask(ctx context.Context, task *JobTask) error
	GetJobTask(ctx context.Context, id string) (*JobTask, error)
	UpdateJobTask(ctx context.Context, task *JobTask) error
}

// MemoryRepository is a thread-safe in-memory repository implementation.
type MemoryRepository struct {
	mu            sync.RWMutex
	notifications map[string]*Notification
	userIndex     map[string][]string // userID -> notification IDs
	tasks         map[string]*JobTask
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		notifications: make(map[string]*Notification),
		userIndex:     make(map[string][]string),
		tasks:         make(map[string]*JobTask),
	}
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
