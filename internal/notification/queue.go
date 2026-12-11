package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"sync"
	"time"
)

// TaskHandlerFunc is the callback function signature for processing a JobTask.
type TaskHandlerFunc func(ctx context.Context, task *JobTask) error

// RedisClient defines the abstraction layer required for Redis queue operations.
type RedisClient interface {
	RPush(ctx context.Context, key string, values ...[]byte) error
	LPop(ctx context.Context, key string) ([]byte, error)
	BLPop(ctx context.Context, timeout time.Duration, keys ...string) (string, []byte, error)
	ZAdd(ctx context.Context, key string, score float64, member string) error
	ZRangeByScoreWithScores(ctx context.Context, key string, min, max float64, offset, count int64) ([]ZMember, error)
	ZRem(ctx context.Context, key string, members ...string) error
	HSet(ctx context.Context, key, field string, value []byte) error
	HGet(ctx context.Context, key, field string) ([]byte, error)
	HDel(ctx context.Context, key string, fields ...string) error
	LLen(ctx context.Context, key string) (int64, error)
}

// ZMember represents a member in a Redis Sorted Set with its score.
type ZMember struct {
	Member string
	Score  float64
}

// QueueConfig configures the asynchronous worker engine.
type QueueConfig struct {
	WorkersCount   int
	DefaultQueue   string
	ScheduledKey   string
	DLQKey         string
	PollInterval   time.Duration
	BaseRetryDelay time.Duration
	MaxRetryDelay  time.Duration
}

// DefaultQueueConfig returns sensible default settings for the Redis queue worker.
func DefaultQueueConfig() QueueConfig {
	return QueueConfig{
		WorkersCount:   5,
		DefaultQueue:   "queue:default",
		ScheduledKey:   "queue:scheduled",
		DLQKey:         "queue:dlq",
		PollInterval:   200 * time.Millisecond,
		BaseRetryDelay: 1 * time.Second,
		MaxRetryDelay:  1 * time.Hour,
	}
}

// QueueWorker manages enqueuing, polling, and dispatching background tasks via Redis.
type QueueWorker struct {
	redis       RedisClient
	cfg         QueueConfig
	handlers    map[string]TaskHandlerFunc
	handlersMu  sync.RWMutex
	retryMu     sync.Mutex
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	isRunning   bool
	isRunningMu sync.Mutex
}

// NewQueueWorker creates a new Redis Queue Worker.
func NewQueueWorker(redis RedisClient, cfg QueueConfig) *QueueWorker {
	if cfg.WorkersCount <= 0 {
		cfg.WorkersCount = 1
	}
	if cfg.DefaultQueue == "" {
		cfg.DefaultQueue = "queue:default"
	}
	if cfg.ScheduledKey == "" {
		cfg.ScheduledKey = "queue:scheduled"
	}
	if cfg.DLQKey == "" {
		cfg.DLQKey = "queue:dlq"
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = 200 * time.Millisecond
	}

	return &QueueWorker{
		redis:    redis,
		cfg:      cfg,
		handlers: make(map[string]TaskHandlerFunc),
	}
}

// RegisterHandler registers a task handler function for a specific job task type.
func (q *QueueWorker) RegisterHandler(taskType string, handler TaskHandlerFunc) {
	q.handlersMu.Lock()
	defer q.handlersMu.Unlock()
	q.handlers[taskType] = handler
}

// Enqueue adds a JobTask to the specified queue or default queue.
func (q *QueueWorker) Enqueue(ctx context.Context, task *JobTask) error {
	if task.ID == "" {
		return errors.New("task id cannot be empty")
	}
	if task.Queue == "" {
		task.Queue = q.cfg.DefaultQueue
	}
	if task.CreatedAt.IsZero() {
		task.CreatedAt = time.Now()
	}

	// If scheduled for future execution, add to scheduled ZSET
	if !task.ExecuteAt.IsZero() && task.ExecuteAt.After(time.Now()) {
		task.Status = JobStatusPending
		return q.EnqueueScheduled(ctx, task)
	}

	task.Status = JobStatusPending
	data, err := json.Marshal(task)
	if err != nil {
		return fmt.Errorf("failed to marshal task: %w", err)
	}

	// Save task details in hash map
	if err := q.redis.HSet(ctx, "tasks", task.ID, data); err != nil {
		return fmt.Errorf("failed to store task state: %w", err)
	}

	// Push task ID to list queue
	if err := q.redis.RPush(ctx, task.Queue, []byte(task.ID)); err != nil {
		return fmt.Errorf("failed to push task to queue %s: %w", task.Queue, err)
	}

	return nil
}

// EnqueueScheduled adds a task to the scheduled ZSET sorted by unix timestamp.
func (q *QueueWorker) EnqueueScheduled(ctx context.Context, task *JobTask) error {
	data, err := json.Marshal(task)
	if err != nil {
		return err
	}

	if err := q.redis.HSet(ctx, "tasks", task.ID, data); err != nil {
		return err
	}

	score := float64(task.ExecuteAt.UnixNano())
	return q.redis.ZAdd(ctx, q.cfg.ScheduledKey, score, task.ID)
}

// Start launches background workers and scheduled task processor loops.
func (q *QueueWorker) Start(ctx context.Context) error {
	q.isRunningMu.Lock()
	if q.isRunning {
		q.isRunningMu.Unlock()
		return errors.New("queue worker is already running")
	}
	q.isRunning = true
	q.ctx, q.cancel = context.WithCancel(ctx)
	q.isRunningMu.Unlock()

	// Launch scheduled tasks ticker loop
	q.wg.Add(1)
	go q.scheduledPollerLoop()

	// Launch worker routines
	for i := 0; i < q.cfg.WorkersCount; i++ {
		q.wg.Add(1)
		workerID := i + 1
		go q.workerLoop(workerID)
	}

	return nil
}

// Stop gracefully stops all background workers and waits for ongoing tasks to finish.
func (q *QueueWorker) Stop() {
	q.isRunningMu.Lock()
	if !q.isRunning {
		q.isRunningMu.Unlock()
		return
	}
	q.cancel()
	q.isRunning = false
	q.isRunningMu.Unlock()

	q.wg.Wait()
}

// scheduledPollerLoop periodically inspects the scheduled ZSET and moves due tasks to active queues.
func (q *QueueWorker) scheduledPollerLoop() {
	defer q.wg.Done()
	ticker := time.NewTicker(q.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-q.ctx.Done():
			return
		case <-ticker.C:
			q.promoteScheduledTasks()
		}
	}
}

func (q *QueueWorker) promoteScheduledTasks() {
	if durable, ok := q.redis.(*redisQueueClient); ok {
		_ = durable.promote(q.ctx, q.cfg.ScheduledKey, q.cfg.DefaultQueue)
		return
	}
	nowScore := float64(time.Now().UnixNano())
	members, err := q.redis.ZRangeByScoreWithScores(q.ctx, q.cfg.ScheduledKey, 0, nowScore, 0, 50)
	if err != nil || len(members) == 0 {
		return
	}

	for _, member := range members {
		taskID := member.Member
		taskData, err := q.redis.HGet(q.ctx, "tasks", taskID)
		if err != nil {
			q.redis.ZRem(q.ctx, q.cfg.ScheduledKey, taskID)
			continue
		}

		var task JobTask
		if err := json.Unmarshal(taskData, &task); err != nil {
			q.redis.ZRem(q.ctx, q.cfg.ScheduledKey, taskID)
			continue
		}

		// Remove from ZSET and push to active queue
		if err := q.redis.ZRem(q.ctx, q.cfg.ScheduledKey, taskID); err == nil {
			if task.Queue == "" {
				task.Queue = q.cfg.DefaultQueue
			}
			q.redis.RPush(q.ctx, task.Queue, []byte(task.ID))
		}
	}
}

// workerLoop is the worker execution routine that consumes tasks from Redis.
func (q *QueueWorker) workerLoop(workerID int) {
	defer q.wg.Done()

	for {
		select {
		case <-q.ctx.Done():
			return
		default:
			if durable, ok := q.redis.(*redisQueueClient); ok {
				taskID, err := durable.claim(q.ctx, q.cfg.DefaultQueue)
				if err == nil && taskID != "" {
					taskContext, cancel := context.WithTimeout(q.ctx, time.Minute)
					q.processTaskByID(taskContext, taskID)
					cancel()
					// Keep the lease on shutdown or storage failure so another worker can recover it.
					q.acknowledgeClaim(durable, taskID)
				} else {
					select {
					case <-q.ctx.Done():
						return
					case <-time.After(q.cfg.PollInterval):
					}
				}
				continue
			}
			_, taskIDBytes, err := q.redis.BLPop(q.ctx, 100*time.Millisecond, q.cfg.DefaultQueue)
			if err != nil || len(taskIDBytes) == 0 {
				continue
			}

			taskID := string(taskIDBytes)
			q.processTaskByID(q.ctx, taskID)
		}
	}
}

func (q *QueueWorker) acknowledgeClaim(redis *redisQueueClient, id string) {
	raw, err := redis.HGet(q.ctx, "tasks", id)
	if err != nil {
		return
	}
	var task JobTask
	if json.Unmarshal(raw, &task) != nil {
		return
	}
	switch task.Status {
	case JobStatusCompleted, JobStatusFailed:
		_ = redis.ZRem(q.ctx, q.cfg.DefaultQueue+":processing", id)
	case JobStatusRetrying:
		_ = redis.acknowledgeRetry(q.ctx, q.cfg.DefaultQueue, q.cfg.ScheduledKey, id)
	}
}

func (q *QueueWorker) processTaskByID(ctx context.Context, taskID string) {
	taskData, err := q.redis.HGet(ctx, "tasks", taskID)
	if err != nil {
		return
	}

	var task JobTask
	if err := json.Unmarshal(taskData, &task); err != nil {
		return
	}

	if task.Status == JobStatusCompleted || task.Status == JobStatusFailed {
		return
	}
	// Update task status to processing
	now := time.Now()
	task.Status = JobStatusProcessing
	task.ProcessedAt = &now
	q.saveTaskState(ctx, &task)

	// Fetch registered handler
	q.handlersMu.RLock()
	handler, exists := q.handlers[task.Type]
	q.handlersMu.RUnlock()

	if !exists {
		q.failTask(ctx, &task, fmt.Errorf("no registered handler for task type: %s", task.Type))
		return
	}

	// Execute handler with panic recovery
	var execErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				execErr = fmt.Errorf("panic in task handler: %v", r)
			}
		}()
		execErr = handler(ctx, &task)
	}()

	if execErr != nil {
		q.handleTaskFailure(ctx, &task, execErr)
	} else {
		q.completeTask(ctx, &task)
	}
}

func (q *QueueWorker) completeTask(ctx context.Context, task *JobTask) {
	now := time.Now()
	task.Status = JobStatusCompleted
	task.CompletedAt = &now
	q.saveTaskState(ctx, task)
}

func (q *QueueWorker) handleTaskFailure(ctx context.Context, task *JobTask, err error) {
	task.RetryCount++
	task.LastError = err.Error()

	if task.CanRetry() {
		task.Status = JobStatusRetrying
		q.saveTaskState(ctx, task)

		// Calculate exponential backoff delay with jitter
		delay := q.calculateBackoff(task.RetryCount)
		task.ExecuteAt = time.Now().Add(delay)
		q.EnqueueScheduled(ctx, task)
	} else {
		q.failTask(ctx, task, err)
	}
}

func (q *QueueWorker) failTask(ctx context.Context, task *JobTask, err error) {
	task.Status = JobStatusFailed
	task.LastError = err.Error()
	q.saveTaskState(ctx, task)

	// Move to Dead Letter Queue (DLQ)
	q.redis.RPush(ctx, q.cfg.DLQKey, []byte(task.ID))
}

func (q *QueueWorker) saveTaskState(ctx context.Context, task *JobTask) {
	data, err := json.Marshal(task)
	if err == nil {
		q.redis.HSet(ctx, "tasks", task.ID, data)
	}
}

func (q *QueueWorker) calculateBackoff(retryCount int) time.Duration {
	base := float64(q.cfg.BaseRetryDelay)
	if base <= 0 {
		base = float64(1 * time.Second)
	}
	multiplier := math.Pow(2, float64(retryCount-1))
	delay := time.Duration(base * multiplier)

	if q.cfg.MaxRetryDelay > 0 && delay > q.cfg.MaxRetryDelay {
		delay = q.cfg.MaxRetryDelay
	}

	// Add random jitter (0-20%)
	jitter := time.Duration(rand.Float64() * 0.2 * float64(delay))
	return delay + jitter
}

// GetQueueStats returns current length of active queue, scheduled ZSET, and DLQ.
func (q *QueueWorker) GetQueueStats(ctx context.Context) (activeLen, scheduledLen, dlqLen int64, err error) {
	activeLen, err = q.redis.LLen(ctx, q.cfg.DefaultQueue)
	if err != nil {
		return
	}
	dlqLen, err = q.redis.LLen(ctx, q.cfg.DLQKey)
	if err != nil {
		return
	}
	if durable, ok := q.redis.(*redisQueueClient); ok {
		scheduledLen, err = durable.client.ZCard(ctx, q.cfg.ScheduledKey).Result()
		return
	}
	members, err := q.redis.ZRangeByScoreWithScores(ctx, q.cfg.ScheduledKey, 0, float64(1e19), 0, -1)
	if err != nil {
		return 0, 0, 0, err
	}
	scheduledLen = int64(len(members))
	return activeLen, scheduledLen, dlqLen, nil
}

func (q *QueueWorker) retryFailedTask(ctx context.Context, taskID string) error {
	q.retryMu.Lock()
	defer q.retryMu.Unlock()
	raw, err := q.redis.HGet(ctx, "tasks", taskID)
	if err != nil {
		return errors.New("failed task payload is unavailable")
	}
	var task JobTask
	if err := json.Unmarshal(raw, &task); err != nil || task.Status != JobStatusFailed {
		return errors.New("task is no longer in the dead-letter queue")
	}
	task.Status = JobStatusPending
	if task.Queue == "" {
		task.Queue = q.cfg.DefaultQueue
	}
	task.RetryCount = 0
	task.LastError = ""
	task.ExecuteAt = time.Time{}
	if durable, ok := q.redis.(*redisQueueClient); ok {
		return durable.retryTask(ctx, q.cfg.DLQKey, task.Queue, &task)
	}
	if err := q.Enqueue(ctx, &task); err != nil {
		return err
	}
	if memory, ok := q.redis.(*MemoryRedisClient); ok {
		memory.removeListEntry(q.cfg.DLQKey, taskID)
	}
	return nil
}
