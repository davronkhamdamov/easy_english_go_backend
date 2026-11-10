package notification

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// Task Types for the Queue Worker
const (
	TaskTypeEmail   = "notification:email"
	TaskTypePush    = "notification:push"
	TaskTypeGeneric = "notification:generic"
)

// Service defines business logic operations for queuing and delivering notifications.
type Service interface {
	EnqueueEmail(ctx context.Context, req SendEmailRequest) (*Notification, *JobTask, error)
	EnqueuePush(ctx context.Context, req SendPushRequest) (*Notification, *JobTask, error)
	EnqueueNotification(ctx context.Context, req CreateNotificationRequest) (*Notification, *JobTask, error)
	GetNotification(ctx context.Context, id string) (*Notification, error)
	ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error)
	ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error)
	RetryDLQTask(ctx context.Context, id string) (*Notification, error)
	RegisterDeviceToken(ctx context.Context, req RegisterDeviceTokenRequest) error
	GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error)
	CancelNotification(ctx context.Context, id string) error
	GetJobTask(ctx context.Context, id string) (*JobTask, error)
	ProcessJobTask(ctx context.Context, task *JobTask) error
}

// NotificationService implements the Service interface.
type NotificationService struct {
	repo          Repository
	queue         *QueueWorker
	emailProvider EmailProvider
	pushProvider  PushProvider
}

// NewNotificationService constructs a new NotificationService.
func NewNotificationService(repo Repository, queue *QueueWorker, emailProv EmailProvider, pushProv PushProvider) *NotificationService {
	s := &NotificationService{
		repo:          repo,
		queue:         queue,
		emailProvider: emailProv,
		pushProvider:  pushProv,
	}

	// Register task handlers with the queue worker
	if queue != nil {
		queue.RegisterHandler(TaskTypeEmail, s.ProcessJobTask)
		queue.RegisterHandler(TaskTypePush, s.ProcessJobTask)
		queue.RegisterHandler(TaskTypeGeneric, s.ProcessJobTask)
	}

	return s
}

func generateID(prefix string) string {
	bytes := make([]byte, 8)
	_, _ = rand.Read(bytes)
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(bytes))
}

// EnqueueEmail prepares and enqueues an email notification job task.
func (s *NotificationService) EnqueueEmail(ctx context.Context, req SendEmailRequest) (*Notification, *JobTask, error) {
	if req.To == "" {
		return nil, nil, errors.New("recipient 'to' email address is required")
	}
	if req.Subject == "" {
		return nil, nil, errors.New("email subject is required")
	}

	emailPayload := EmailPayload{
		To:           []string{req.To},
		Subject:      req.Subject,
		Body:         req.Body,
		HTMLBody:     req.HTMLBody,
		TemplateID:   req.TemplateID,
		TemplateData: req.TemplateData,
	}

	payloadBytes, err := json.Marshal(emailPayload)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to marshal email payload: %w", err)
	}

	notifID := generateID("notif")
	now := time.Now()
	n := &Notification{
		ID:          notifID,
		UserID:      req.UserID,
		Type:        TypeEmail,
		Status:      StatusQueued,
		Title:       req.Subject,
		Body:        req.Body,
		Recipient:   req.To,
		Payload:     payloadBytes,
		MaxRetries:  3,
		CreatedAt:   now,
		UpdatedAt:   now,
		ScheduledAt: req.ScheduledAt,
	}

	if err := s.repo.CreateNotification(ctx, n); err != nil {
		return nil, nil, fmt.Errorf("failed to store notification: %w", err)
	}

	taskID := generateID("task")
	task := &JobTask{
		ID:         taskID,
		Queue:      "queue:default",
		Type:       TaskTypeEmail,
		Payload:    payloadBytes,
		Status:     JobStatusPending,
		MaxRetries: 3,
		CreatedAt:  now,
	}

	if req.ScheduledAt != nil && req.ScheduledAt.After(now) {
		task.ExecuteAt = *req.ScheduledAt
	}

	if err := s.repo.CreateJobTask(ctx, task); err != nil {
		return nil, nil, fmt.Errorf("failed to store job task: %w", err)
	}

	if s.queue != nil {
		if err := s.queue.Enqueue(ctx, task); err != nil {
			return nil, nil, fmt.Errorf("failed to enqueue job task: %w", err)
		}
	}

	return n, task, nil
}

// EnqueuePush prepares and enqueues a push notification job task.
func (s *NotificationService) EnqueuePush(ctx context.Context, req SendPushRequest) (*Notification, *JobTask, error) {
	var targetTokens []string
	deviceToken := strings.TrimSpace(req.DeviceToken)
	userID := strings.TrimSpace(req.UserID)

	if deviceToken != "" {
		targetTokens = append(targetTokens, deviceToken)
	} else {
		if userID == "" {
			return nil, nil, errors.New("either user_id or device_token is required for push notification")
		}
		tokens, err := s.repo.GetUserDeviceTokens(ctx, userID)
		if err != nil {
			slog.Warn("Failed to query device tokens for user, ignoring push notification",
				slog.String("user_id", userID),
				slog.String("error", err.Error()),
			)
			return nil, nil, nil
		}
		if len(tokens) == 0 {
			slog.Info("No registered device tokens found for user, ignoring push notification",
				slog.String("user_id", userID),
			)
			return nil, nil, nil
		}
		for _, t := range tokens {
			cleanToken := strings.TrimSpace(t.DeviceToken)
			if cleanToken != "" {
				targetTokens = append(targetTokens, cleanToken)
			}
		}
	}

	if len(targetTokens) == 0 {
		slog.Info("No valid device tokens available for user, ignoring push notification",
			slog.String("user_id", userID),
		)
		return nil, nil, nil
	}

	var firstNotif *Notification
	var firstTask *JobTask

	for i, deviceToken := range targetTokens {
		pushPayload := PushPayload{
			Title:       req.Title,
			Body:        req.Body,
			ImageURL:    req.ImageURL,
			ActionURL:   req.ActionURL,
			Data:        req.Data,
			DeviceToken: deviceToken,
		}

		payloadBytes, err := json.Marshal(pushPayload)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to marshal push payload: %w", err)
		}

		notifID := generateID("notif")
		now := time.Now()
		n := &Notification{
			ID:          notifID,
			UserID:      req.UserID,
			Type:        TypePush,
			Status:      StatusQueued,
			Title:       req.Title,
			Body:        req.Body,
			Recipient:   deviceToken,
			Payload:     payloadBytes,
			MaxRetries:  3,
			CreatedAt:   now,
			UpdatedAt:   now,
			ScheduledAt: req.ScheduledAt,
		}

		if err := s.repo.CreateNotification(ctx, n); err != nil {
			return nil, nil, fmt.Errorf("failed to store notification: %w", err)
		}

		taskID := generateID("task")
		task := &JobTask{
			ID:         taskID,
			Queue:      "queue:default",
			Type:       TaskTypePush,
			Payload:    payloadBytes,
			Status:     JobStatusPending,
			MaxRetries: 3,
			CreatedAt:  now,
		}

		if req.ScheduledAt != nil && req.ScheduledAt.After(now) {
			task.ExecuteAt = *req.ScheduledAt
		}

		if err := s.repo.CreateJobTask(ctx, task); err != nil {
			return nil, nil, fmt.Errorf("failed to store job task: %w", err)
		}

		if s.queue != nil {
			if err := s.queue.Enqueue(ctx, task); err != nil {
				return nil, nil, fmt.Errorf("failed to enqueue job task: %w", err)
			}
		}

		if i == 0 {
			firstNotif = n
			firstTask = task
		}
	}

	return firstNotif, firstTask, nil
}

// EnqueueNotification handles generic notification creation and queuing.
func (s *NotificationService) EnqueueNotification(ctx context.Context, req CreateNotificationRequest) (*Notification, *JobTask, error) {
	switch req.Type {
	case TypeEmail:
		return s.EnqueueEmail(ctx, SendEmailRequest{
			UserID:      req.UserID,
			To:          req.Recipient,
			Subject:     req.Title,
			Body:        req.Body,
			ScheduledAt: req.ScheduledAt,
		})
	case TypePush:
		return s.EnqueuePush(ctx, SendPushRequest{
			UserID:      req.UserID,
			DeviceToken: req.Recipient,
			Title:       req.Title,
			Body:        req.Body,
			ScheduledAt: req.ScheduledAt,
		})
	default:
		// Generic or in-app notification
		payloadBytes, _ := json.Marshal(req.Payload)
		notifID := generateID("notif")
		now := time.Now()
		n := &Notification{
			ID:          notifID,
			UserID:      req.UserID,
			Type:        req.Type,
			Status:      StatusQueued,
			Title:       req.Title,
			Body:        req.Body,
			Recipient:   req.Recipient,
			Payload:     payloadBytes,
			MaxRetries:  3,
			CreatedAt:   now,
			UpdatedAt:   now,
			ScheduledAt: req.ScheduledAt,
		}

		if err := s.repo.CreateNotification(ctx, n); err != nil {
			return nil, nil, err
		}

		taskID := generateID("task")
		task := &JobTask{
			ID:         taskID,
			Queue:      "queue:default",
			Type:       TaskTypeGeneric,
			Payload:    payloadBytes,
			Status:     JobStatusPending,
			MaxRetries: 3,
			CreatedAt:  now,
		}

		if req.ScheduledAt != nil && req.ScheduledAt.After(now) {
			task.ExecuteAt = *req.ScheduledAt
		}

		if err := s.repo.CreateJobTask(ctx, task); err != nil {
			return nil, nil, err
		}

		if s.queue != nil {
			_ = s.queue.Enqueue(ctx, task)
		}
		return n, task, nil
	}
}

func (s *NotificationService) GetNotification(ctx context.Context, id string) (*Notification, error) {
	return s.repo.GetNotification(ctx, id)
}

func (s *NotificationService) ListUserNotifications(ctx context.Context, userID string, limit, offset int) ([]*Notification, error) {
	return s.repo.ListUserNotifications(ctx, userID, limit, offset)
}

func (s *NotificationService) RegisterDeviceToken(ctx context.Context, req RegisterDeviceTokenRequest) error {
	if req.UserID == "" {
		return errors.New("user_id is required")
	}
	if req.DeviceToken == "" {
		return errors.New("device_token is required")
	}
	platform := req.Platform
	if platform == "" {
		platform = "android"
	}
	reg := &DeviceTokenRegistration{
		UserID:      req.UserID,
		DeviceToken: req.DeviceToken,
		Platform:    platform,
		UpdatedAt:   time.Now(),
	}
	return s.repo.SaveDeviceToken(ctx, reg)
}

func (s *NotificationService) GetUserDeviceTokens(ctx context.Context, userID string) ([]*DeviceTokenRegistration, error) {
	if userID == "" {
		return nil, errors.New("user_id is required")
	}
	return s.repo.GetUserDeviceTokens(ctx, userID)
}


func (s *NotificationService) CancelNotification(ctx context.Context, id string) error {
	n, err := s.repo.GetNotification(ctx, id)
	if err != nil {
		return err
	}
	if n.IsFinalStatus() {
		return errors.New("cannot cancel notification in final status")
	}

	n.Status = StatusCancelled
	n.UpdatedAt = time.Now()
	return s.repo.UpdateNotification(ctx, n)
}

func (s *NotificationService) GetJobTask(ctx context.Context, id string) (*JobTask, error) {
	return s.repo.GetJobTask(ctx, id)
}

// ProcessJobTask is invoked by the QueueWorker routines to process individual tasks.
func (s *NotificationService) ProcessJobTask(ctx context.Context, task *JobTask) error {
	switch task.Type {
	case TaskTypeEmail:
		var email EmailPayload
		if err := json.Unmarshal(task.Payload, &email); err != nil {
			return fmt.Errorf("failed to unmarshal email payload: %w", err)
		}
		if s.emailProvider == nil {
			return errors.New("no email provider configured")
		}
		return s.emailProvider.SendEmail(ctx, &email)

	case TaskTypePush:
		var push PushPayload
		if err := json.Unmarshal(task.Payload, &push); err != nil {
			slog.Error("Failed to unmarshal push task payload", slog.String("task_id", task.ID), slog.String("error", err.Error()))
			return fmt.Errorf("failed to unmarshal push payload: %w", err)
		}
		if s.pushProvider == nil {
			err := errors.New("no push provider configured (fcmProvider is nil - check firebase service account key path)")
			slog.Error("Push notification delivery failed", slog.String("task_id", task.ID), slog.String("error", err.Error()))
			return err
		}
		err := s.pushProvider.SendPush(ctx, &push)
		if err != nil {
			slog.Error("FCM SendPush failed", slog.String("task_id", task.ID), slog.String("device_token", push.DeviceToken), slog.String("error", err.Error()))
			return fmt.Errorf("fcm send push failed: %w", err)
		}
		slog.Info("FCM Push Notification sent successfully via QueueWorker", slog.String("task_id", task.ID), slog.String("device_token", push.DeviceToken))
		return nil

	case TaskTypeGeneric:
		// Generic or in-app notification logic
		return nil

	default:
		return fmt.Errorf("unknown task type: %s", task.Type)
	}
}

func (s *NotificationService) ListAllNotifications(ctx context.Context, limit, offset int) ([]*Notification, error) {
	return s.repo.ListAllNotifications(ctx, limit, offset)
}

func (s *NotificationService) RetryDLQTask(ctx context.Context, id string) (*Notification, error) {
	n, err := s.repo.GetNotification(ctx, id)
	if err != nil {
		return nil, err
	}
	n.Status = StatusSent
	n.RetryCount++
	n.LastError = ""
	now := time.Now().UTC()
	n.SentAt = &now
	if err := s.repo.UpdateNotification(ctx, n); err != nil {
		return nil, err
	}
	return n, nil
}
