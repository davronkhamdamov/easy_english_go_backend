package audit

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type AuditService struct {
	repo Repository
}

func NewAuditService(repo Repository) *AuditService {
	return &AuditService{repo: repo}
}

func (s *AuditService) RecordLog(ctx context.Context, req CreateAuditLogRequest) (*AuditLog, error) {
	adminEmail := strings.TrimSpace(req.AdminEmail)
	if adminEmail == "" {
		adminEmail = "admin.lead@easyielts.com"
	}

	log := &AuditLog{
		ID:         fmt.Sprintf("audit_%d", time.Now().UnixNano()),
		Action:     strings.TrimSpace(req.Action),
		AdminEmail: adminEmail,
		Target:     strings.TrimSpace(req.Target),
		Details:    strings.TrimSpace(req.Details),
		Timestamp:  time.Now().UTC(),
	}

	if err := s.repo.Create(ctx, log); err != nil {
		return nil, err
	}

	return log, nil
}

func (s *AuditService) ListLogs(ctx context.Context, limit, offset int) ([]*AuditLog, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.repo.List(ctx, limit, offset)
}
