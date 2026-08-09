package audit

import (
	"context"
	"sync"
	"time"
)

type MemoryRepository struct {
	mu   sync.RWMutex
	logs []*AuditLog
}

func NewMemoryRepository() *MemoryRepository {
	repo := &MemoryRepository{
		logs: []*AuditLog{},
	}
	repo.seedInitialData()
	return repo
}

func (m *MemoryRepository) seedInitialData() {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	m.logs = []*AuditLog{
		{
			ID:         "audit_1",
			Action:     "ADMIN_LOGIN",
			AdminEmail: "admin.lead@easyielts.com",
			Target:     "Go Gateway REST API",
			Details:    "Super Admin authenticated session via JWT",
			Timestamp:  now.Add(-60 * time.Minute),
		},
		{
			ID:         "audit_2",
			Action:     "DISPATCH_PUSH",
			AdminEmail: "admin.lead@easyielts.com",
			Target:     "topic:study_reminders",
			Details:    "Enqueued daily IELTS speaking practice drill via Go Gateway",
			Timestamp:  now.Add(-30 * time.Minute),
		},
	}
}

func (m *MemoryRepository) Create(ctx context.Context, log *AuditLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.logs = append([]*AuditLog{log}, m.logs...)
	return nil
}

func (m *MemoryRepository) List(ctx context.Context, limit, offset int) ([]*AuditLog, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if offset >= len(m.logs) {
		return []*AuditLog{}, nil
	}

	end := offset + limit
	if limit <= 0 || end > len(m.logs) {
		end = len(m.logs)
	}

	res := make([]*AuditLog, 0, end-offset)
	for i := offset; i < end; i++ {
		cp := *m.logs[i]
		res = append(res, &cp)
	}
	return res, nil
}
