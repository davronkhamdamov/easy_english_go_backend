package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDomainModelsValidation(t *testing.T) {
	t.Run("Notification Validation", func(t *testing.T) {
		n := Notification{
			ID:        "n1",
			UserID:    "u1",
			Type:      TypeEmail,
			Recipient: "user@example.com",
		}
		if err := n.Validate(); err != nil {
			t.Fatalf("expected valid notification, got: %v", err)
		}

		invalid := Notification{ID: ""}
		if err := invalid.Validate(); err == nil {
			t.Fatal("expected error for empty notification ID")
		}
	})

	t.Run("PushPayload Validation", func(t *testing.T) {
		p := PushPayload{
			Title:       "Hello",
			Body:        "World",
			DeviceToken: "fcm_token_123",
		}
		if err := p.Validate(); err != nil {
			t.Fatalf("expected valid push payload, got: %v", err)
		}

		invalid := PushPayload{Title: "No Token"}
		if err := invalid.Validate(); err == nil {
			t.Fatal("expected error for missing device token")
		}
	})

	t.Run("EmailPayload Validation", func(t *testing.T) {
		e := EmailPayload{
			To:      []string{"test@example.com"},
			Subject: "Welcome",
			Body:    "Hello world!",
		}
		if err := e.Validate(); err != nil {
			t.Fatalf("expected valid email payload, got: %v", err)
		}

		invalid := EmailPayload{Subject: "No recipient"}
		if err := invalid.Validate(); err == nil {
			t.Fatal("expected error for missing 'to' recipient")
		}
	})
}

func TestQueueWorkerExecution(t *testing.T) {
	redis := NewMemoryRedisClient()
	cfg := DefaultQueueConfig()
	cfg.PollInterval = 20 * time.Millisecond
	cfg.BaseRetryDelay = 10 * time.Millisecond
	worker := NewQueueWorker(redis, cfg)

	var processedCount int
	var mu syncMutex // helper wrapper
	processedCh := make(chan string, 10)

	worker.RegisterHandler(TaskTypeEmail, func(ctx context.Context, task *JobTask) error {
		_ = mu
		processedCh <- task.ID
		processedCount++
		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := worker.Start(ctx); err != nil {
		t.Fatalf("failed to start worker: %v", err)
	}
	defer worker.Stop()

	// Enqueue Task
	task := &JobTask{
		ID:         "task_test_1",
		Queue:      cfg.DefaultQueue,
		Type:       TaskTypeEmail,
		Payload:    []byte(`{"to":["test@example.com"],"subject":"Hi"}`),
		Status:     JobStatusPending,
		MaxRetries: 3,
		CreatedAt:  time.Now(),
	}

	if err := worker.Enqueue(ctx, task); err != nil {
		t.Fatalf("failed to enqueue task: %v", err)
	}

	select {
	case id := <-processedCh:
		if id != "task_test_1" {
			t.Fatalf("unexpected task ID processed: %s", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for worker to process task")
	}
}

type syncMutex struct{}

func TestNotificationServiceAndProviders(t *testing.T) {
	repo := NewMemoryRepository()
	redis := NewMemoryRedisClient()
	cfg := DefaultQueueConfig()
	cfg.PollInterval = 20 * time.Millisecond
	worker := NewQueueWorker(redis, cfg)

	emailProv := NewMockEmailProvider()
	pushProv := NewMockPushProvider()

	svc := NewNotificationService(repo, worker, emailProv, pushProv)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := worker.Start(ctx); err != nil {
		t.Fatalf("failed to start worker: %v", err)
	}
	defer worker.Stop()

	t.Run("Enqueue and Process Email", func(t *testing.T) {
		req := SendEmailRequest{
			UserID:  "usr_100",
			To:      "alice@example.com",
			Subject: "Welcome to Easy!",
			Body:    "Thanks for joining.",
		}

		notif, task, err := svc.EnqueueEmail(ctx, req)
		if err != nil {
			t.Fatalf("EnqueueEmail failed: %v", err)
		}

		if notif.Status != StatusQueued {
			t.Fatalf("expected status %s, got %s", StatusQueued, notif.Status)
		}

		// Wait for worker to deliver email via MockEmailProvider
		time.Sleep(150 * time.Millisecond)

		if emailProv.GetSentCount() != 1 {
			t.Fatalf("expected 1 email sent, got %d", emailProv.GetSentCount())
		}

		_ = task
	})

	t.Run("Enqueue and Process Push", func(t *testing.T) {
		if err := svc.RegisterDeviceToken(ctx, RegisterDeviceTokenRequest{UserID: "usr_200", DeviceToken: "token_abc_123"}); err != nil {
			t.Fatal(err)
		}
		req := SendPushRequest{
			UserID:      "usr_200",
			DeviceToken: "token_abc_123",
			Title:       "New Message",
			Body:        "You have a new unread message",
		}

		_, _, err := svc.EnqueuePush(ctx, req)
		if err != nil {
			t.Fatalf("EnqueuePush failed: %v", err)
		}

		time.Sleep(150 * time.Millisecond)

		if pushProv.GetSentCount() != 1 {
			t.Fatalf("expected 1 push notification sent, got %d", pushProv.GetSentCount())
		}
	})

	t.Run("Enqueue Push With No Tokens Ignored", func(t *testing.T) {
		req := SendPushRequest{
			UserID: "usr_no_tokens_999",
			Title:  "Ignored Message",
			Body:   "This user has no device tokens",
		}

		notif, task, err := svc.EnqueuePush(ctx, req)
		if err != nil {
			t.Fatalf("expected no error when ignoring missing tokens, got: %v", err)
		}
		if notif != nil || task != nil {
			t.Fatalf("expected nil notification and task, got notif=%v, task=%v", notif, task)
		}
	})
}

func TestHTTPHandlers(t *testing.T) {
	repo := NewMemoryRepository()
	redis := NewMemoryRedisClient()
	cfg := DefaultQueueConfig()
	worker := NewQueueWorker(redis, cfg)
	emailProv := NewMockEmailProvider()
	pushProv := NewMockPushProvider()
	svc := NewNotificationService(repo, worker, emailProv, pushProv)
	h := NewHandler(svc, worker)

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	t.Run("POST /api/v1/notifications/email", func(t *testing.T) {
		body := map[string]any{
			"user_id": "usr_300",
			"to":      "bob@example.com",
			"subject": "Test HTTP Email",
			"body":    "HTTP Body content",
		}
		jsonBytes, _ := json.Marshal(body)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/email", bytes.NewBuffer(jsonBytes))
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected status 202 Accepted, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /api/v1/notifications/push", func(t *testing.T) {
		body := map[string]any{
			"user_id":      "usr_push_100",
			"device_token": "fcm_push_token_888",
			"title":        "Test HTTP Push",
			"body":         "HTTP Push body content",
		}
		jsonBytes, _ := json.Marshal(body)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/push", bytes.NewBuffer(jsonBytes))
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected status 202 Accepted, got %d. Body: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("POST /api/v1/notifications/push - ignore missing device tokens", func(t *testing.T) {
		body := map[string]any{
			"user_id": "usr_12345678",
			"title":   "Test Push Ignored",
			"body":    "Push body content",
		}
		jsonBytes, _ := json.Marshal(body)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/push", bytes.NewBuffer(jsonBytes))
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
		}

		var res map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if res["status"] != "ignored" {
			t.Fatalf("expected status 'ignored', got %v", res["status"])
		}
	})

	t.Run("POST & GET /api/v1/notifications/devices", func(t *testing.T) {
		body := map[string]any{
			"user_id":      "usr_400",
			"device_token": "fcm_test_token_999",
			"platform":     "android",
		}
		jsonBytes, _ := json.Marshal(body)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/devices", bytes.NewBuffer(jsonBytes))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200 OK, got %d. Body: %s", rec.Code, rec.Body.String())
		}

		getReq := httptest.NewRequest(http.MethodGet, "/api/v1/notifications/devices/usr_400", nil)
		getRec := httptest.NewRecorder()
		mux.ServeHTTP(getRec, getReq)

		if getRec.Code != http.StatusOK {
			t.Fatalf("expected status 200 OK for GET devices, got %d", getRec.Code)
		}

		var res map[string]any
		if err := json.NewDecoder(getRec.Body).Decode(&res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if count, ok := res["count"].(float64); !ok || count != 1 {
			t.Fatalf("expected 1 device registered, got %v", res["count"])
		}
	})

	t.Run("GET /api/v1/queue/stats", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/queue/stats", nil)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200 OK, got %d", rec.Code)
		}

		var stats map[string]any
		if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
			t.Fatalf("failed to decode stats JSON: %v", err)
		}

		if _, ok := stats["active_queue_len"]; !ok {
			t.Fatal("expected active_queue_len in stats response")
		}
	})
}
