package notification

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// EmailProvider defines the interface for third-party email delivery services (SendGrid, AWS SES, Resend).
type EmailProvider interface {
	SendEmail(ctx context.Context, email *EmailPayload) error
}

// PushProvider defines the interface for third-party push notification providers (FCM, APNs).
type PushProvider interface {
	SendPush(ctx context.Context, push *PushPayload) error
}

// MockEmailProvider is an in-memory test double for EmailProvider.
type MockEmailProvider struct {
	mu           sync.Mutex
	SentEmails   []*EmailPayload
	ShouldFail   bool
	FailureError error
}

func NewMockEmailProvider() *MockEmailProvider {
	return &MockEmailProvider{
		SentEmails: make([]*EmailPayload, 0),
	}
}

func (m *MockEmailProvider) SendEmail(ctx context.Context, email *EmailPayload) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.ShouldFail {
		if m.FailureError != nil {
			return m.FailureError
		}
		return errors.New("mock email provider: failed to deliver email")
	}

	if err := email.Validate(); err != nil {
		return fmt.Errorf("invalid email payload: %w", err)
	}

	m.SentEmails = append(m.SentEmails, email)
	return nil
}

func (m *MockEmailProvider) GetSentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.SentEmails)
}

// MockPushProvider is an in-memory test double for PushProvider.
type MockPushProvider struct {
	mu           sync.Mutex
	SentPushes   []*PushPayload
	ShouldFail   bool
	FailureError error
}

func NewMockPushProvider() *MockPushProvider {
	return &MockPushProvider{
		SentPushes: make([]*PushPayload, 0),
	}
}

func (m *MockPushProvider) SendPush(ctx context.Context, push *PushPayload) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.ShouldFail {
		if m.FailureError != nil {
			return m.FailureError
		}
		return errors.New("mock push provider: failed to deliver push notification")
	}

	if err := push.Validate(); err != nil {
		return fmt.Errorf("invalid push payload: %w", err)
	}

	m.SentPushes = append(m.SentPushes, push)
	return nil
}

func (m *MockPushProvider) GetSentCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.SentPushes)
}

// SMTPConfig contains SMTP credentials for real email delivery if needed.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}
