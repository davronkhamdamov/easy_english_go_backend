package notification

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestQueueRetriesScheduledTask(t *testing.T) {
	ctx := t.Context()
	redis := NewMemoryRedisClient()
	cfg := DefaultQueueConfig()
	cfg.WorkersCount = 1
	cfg.PollInterval = 10 * time.Millisecond
	cfg.BaseRetryDelay = 10 * time.Millisecond
	worker := NewQueueWorker(redis, cfg)
	completed := make(chan struct{})
	worker.RegisterHandler(TaskTypePush, func(_ context.Context, task *JobTask) error {
		if task.RetryCount == 0 {
			return errors.New("temporary delivery failure")
		}
		close(completed)
		return nil
	})

	task := &JobTask{ID: "scheduled-push", Type: TaskTypePush, MaxRetries: 3, ExecuteAt: time.Now().Add(time.Second)}
	if err := worker.Enqueue(ctx, task); err != nil {
		t.Fatal(err)
	}
	scheduled, err := redis.ZRangeByScoreWithScores(ctx, cfg.ScheduledKey, 0, float64(task.ExecuteAt.UnixNano()), 0, -1)
	if err != nil || len(scheduled) != 1 || scheduled[0].Member != task.ID {
		t.Fatalf("scheduled queue = %v, err = %v", scheduled, err)
	}
	if err := worker.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(worker.Stop)
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("scheduled job did not run and retry")
	}
	worker.Stop()

	data, err := redis.HGet(ctx, "tasks", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var stored JobTask
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status != JobStatusCompleted || stored.RetryCount != 1 || stored.CompletedAt == nil {
		t.Errorf("unexpected completed job: %+v", stored)
	}
}
