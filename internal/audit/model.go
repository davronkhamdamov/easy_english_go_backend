package audit

import (
	"context"
	"time"
)

// AuditLog represents an administrative audit trail record.
type AuditLog struct {
	ID         string    `json:"id"`
	Action     string    `json:"action"`
	AdminEmail string    `json:"admin_email"`
	Target     string    `json:"target"`
	Details    string    `json:"details"`
	Timestamp  time.Time `json:"timestamp"`
}

// CreateAuditLogRequest DTO.
type CreateAuditLogRequest struct {
	Action     string `json:"action"`
	AdminEmail string `json:"admin_email"`
	Target     string `json:"target"`
	Details    string `json:"details"`
}

// Repository defines storage interface for audit logs.
type Repository interface {
	Create(ctx context.Context, log *AuditLog) error
	List(ctx context.Context, limit, offset int) ([]*AuditLog, error)
}

// Service defines business logic for audit trails.
type Service interface {
	RecordLog(ctx context.Context, req CreateAuditLogRequest) (*AuditLog, error)
	ListLogs(ctx context.Context, limit, offset int) ([]*AuditLog, error)
}
