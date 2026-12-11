package notification

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// NotificationType defines the supported notification delivery channels.
type NotificationType string

const (
	TypeEmail NotificationType = "email"
	TypePush  NotificationType = "push"
	TypeSMS   NotificationType = "sms"
	TypeInApp NotificationType = "in_app"
)

// NotificationStatus tracks the lifecycle state of a notification.
type NotificationStatus string

const (
	StatusPending    NotificationStatus = "pending"
	StatusQueued     NotificationStatus = "queued"
	StatusProcessing NotificationStatus = "processing"
	StatusSent       NotificationStatus = "sent"
	StatusFailed     NotificationStatus = "failed"
	StatusCancelled  NotificationStatus = "cancelled"
)

// JobStatus tracks the execution state of an async queue job task.
type JobStatus string

const (
	JobStatusPending    JobStatus = "pending"
	JobStatusProcessing JobStatus = "processing"
	JobStatusCompleted  JobStatus = "completed"
	JobStatusFailed     JobStatus = "failed"
	JobStatusRetrying   JobStatus = "retrying"
	JobStatusCancelled  JobStatus = "cancelled"
)

// Notification is the primary domain model for user-facing notifications.
type Notification struct {
	ID          string             `json:"id"`
	UserID      string             `json:"user_id"`
	Type        NotificationType   `json:"type"`
	Status      NotificationStatus `json:"status"`
	Title       string             `json:"title"`
	Body        string             `json:"body"`
	Recipient   string             `json:"recipient"` // Email address, FCM token, or phone number
	Payload     json.RawMessage    `json:"payload,omitempty" swaggertype:"object"`
	RetryCount  int                `json:"retry_count"`
	MaxRetries  int                `json:"max_retries"`
	LastError   string             `json:"last_error,omitempty"`
	CreatedAt   time.Time          `json:"created_at"`
	UpdatedAt   time.Time          `json:"updated_at"`
	ScheduledAt *time.Time         `json:"scheduled_at,omitempty"`
	SentAt      *time.Time         `json:"sent_at,omitempty"`
}

// Validate checks if the notification record is valid before persisting/queuing.
func (n *Notification) Validate() error {
	if n.ID == "" {
		return errors.New("notification id cannot be empty")
	}
	if n.UserID == "" {
		return errors.New("user_id cannot be empty")
	}
	if n.Recipient == "" {
		return errors.New("recipient cannot be empty")
	}
	if n.Type == "" {
		return errors.New("notification type is required")
	}
	switch n.Type {
	case TypeEmail, TypePush, TypeSMS, TypeInApp:
	default:
		return fmt.Errorf("unsupported notification type: %s", n.Type)
	}
	return nil
}

// IsFinalStatus returns true if the notification has reached a terminal state.
func (n *Notification) IsFinalStatus() bool {
	return n.Status == StatusSent || n.Status == StatusCancelled || (n.Status == StatusFailed && n.RetryCount >= n.MaxRetries)
}

// PushPayload defines the specialized structure for Push Notifications (FCM / APNs).
type PushPayload struct {
	AccountID   string            `json:"account_id,omitempty"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Badge       int               `json:"badge,omitempty"`
	Sound       string            `json:"sound,omitempty"`
	ImageURL    string            `json:"image_url,omitempty"`
	ActionURL   string            `json:"action_url,omitempty"`
	Data        map[string]string `json:"data,omitempty"`
	DeviceToken string            `json:"device_token"`
	Priority    string            `json:"priority,omitempty"` // "high" or "normal"
	Topic       string            `json:"topic,omitempty"`
	TTL         int               `json:"ttl,omitempty"` // Time-to-live in seconds
}

// Validate verifies required push notification fields.
func (p *PushPayload) Validate() error {
	if p.DeviceToken == "" {
		return errors.New("push payload requires a valid device_token")
	}
	if p.Title == "" && p.Body == "" {
		return errors.New("push payload must contain at least a title or body")
	}
	return nil
}

// EmailPayload defines the structure for Email Notifications.
type EmailPayload struct {
	To           []string       `json:"to"`
	From         string         `json:"from"`
	Subject      string         `json:"subject"`
	Body         string         `json:"body"`
	HTMLBody     string         `json:"html_body,omitempty"`
	TemplateID   string         `json:"template_id,omitempty"`
	TemplateData map[string]any `json:"template_data,omitempty"`
}

// Validate verifies required email notification fields.
func (e *EmailPayload) Validate() error {
	if len(e.To) == 0 {
		return errors.New("email payload requires at least one recipient in 'to'")
	}
	if e.Subject == "" {
		return errors.New("email subject cannot be empty")
	}
	if e.Body == "" && e.HTMLBody == "" && e.TemplateID == "" {
		return errors.New("email body or template_id must be provided")
	}
	return nil
}

// JobTask is the background job representation serialized into Redis queues.
type JobTask struct {
	NotificationID string     `json:"notification_id,omitempty"`
	ID             string     `json:"id"`
	Queue          string     `json:"queue"`
	Type           string     `json:"type"` // e.g. "notification:email", "notification:push"
	Payload        []byte     `json:"payload"`
	Status         JobStatus  `json:"status"`
	Priority       int        `json:"priority"` // Higher integer = higher priority
	RetryCount     int        `json:"retry_count"`
	MaxRetries     int        `json:"max_retries"`
	LastError      string     `json:"last_error,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	ExecuteAt      time.Time  `json:"execute_at"`
	ProcessedAt    *time.Time `json:"processed_at,omitempty"`
	CompletedAt    *time.Time `json:"completed_at,omitempty"`
}

// IsDue returns true if the task is scheduled to be executed now or in the past.
func (j *JobTask) IsDue() bool {
	if j.ExecuteAt.IsZero() {
		return true
	}
	return time.Now().After(j.ExecuteAt) || time.Now().Equal(j.ExecuteAt)
}

// CanRetry determines whether a failed task can be retried based on max retries.
func (j *JobTask) CanRetry() bool {
	return j.RetryCount < j.MaxRetries
}

// CreateNotificationRequest represents the payload received by API handlers to send a notification.
type CreateNotificationRequest struct {
	UserID      string           `json:"user_id"`
	Type        NotificationType `json:"type"`
	Title       string           `json:"title"`
	Body        string           `json:"body"`
	Recipient   string           `json:"recipient"`
	Payload     map[string]any   `json:"payload,omitempty"`
	ScheduledAt *time.Time       `json:"scheduled_at,omitempty"`
}

// SendEmailRequest represents an API request to queue an email.
type SendEmailRequest struct {
	UserID       string         `json:"user_id"`
	To           string         `json:"to"`
	Subject      string         `json:"subject"`
	Body         string         `json:"body"`
	HTMLBody     string         `json:"html_body,omitempty"`
	TemplateID   string         `json:"template_id,omitempty"`
	TemplateData map[string]any `json:"template_data,omitempty"`
	ScheduledAt  *time.Time     `json:"scheduled_at,omitempty"`
}

// SendPushRequest represents an API request to queue a push notification.
type SendPushRequest struct {
	UserID      string            `json:"user_id"`
	DeviceToken string            `json:"device_token"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	ImageURL    string            `json:"image_url,omitempty"`
	ActionURL   string            `json:"action_url,omitempty"`
	Data        map[string]string `json:"data,omitempty"`
	ScheduledAt *time.Time        `json:"scheduled_at,omitempty"`
}

// DeviceTokenRegistration represents a user's registered device push token.
type DeviceTokenRegistration struct {
	UserID      string    `json:"user_id"`
	DeviceToken string    `json:"device_token"`
	Platform    string    `json:"platform"` // "android", "ios", "web"
	UpdatedAt   time.Time `json:"updated_at"`
}

// RegisterDeviceTokenRequest represents the API payload for registering an FCM token.
type RegisterDeviceTokenRequest struct {
	UserID      string `json:"user_id"`
	DeviceToken string `json:"device_token"`
	Platform    string `json:"platform,omitempty"`
}
