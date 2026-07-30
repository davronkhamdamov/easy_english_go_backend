package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Event represents a generic domain event payload within the modular monolith.
type Event struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	AggregateID string            `json:"aggregate_id"`
	Payload     map[string]any    `json:"payload"`
	Timestamp   time.Time         `json:"timestamp"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// NewEvent constructs a new Event with auto-generated UUID and UTC timestamp if unassigned.
func NewEvent(eventType string, aggregateID string, payload map[string]any) *Event {
	return &Event{
		ID:          uuid.New().String(),
		Type:        eventType,
		AggregateID: aggregateID,
		Payload:     payload,
		Timestamp:   time.Now().UTC(),
		Metadata:    make(map[string]string),
	}
}

// EventHandler defines the function signature for consuming domain events.
type EventHandler func(ctx context.Context, event *Event) error

// Publisher defines the interface for publishing events to a stream/topic.
type Publisher interface {
	Publish(ctx context.Context, stream string, event *Event) error
}

// Subscriber defines the interface for subscribing to event streams with consumer groups.
type Subscriber interface {
	Subscribe(ctx context.Context, stream string, group string, consumer string, handler EventHandler) error
}

// EventBus combines Publisher and Subscriber with lifecycle management.
type EventBus interface {
	Publisher
	Subscriber
	Close() error
}

// -----------------------------------------------------------------------------
// Redis Streams Implementation
// -----------------------------------------------------------------------------

// RedisEventBus implements EventBus backed by Redis Streams (hot path).
type RedisEventBus struct {
	client *redis.Client
	cancel context.CancelFunc
	ctx    context.Context
	wg     sync.WaitGroup
}

// NewRedisEventBus initializes a new Redis Streams event bus.
func NewRedisEventBus(client *redis.Client) *RedisEventBus {
	ctx, cancel := context.WithCancel(context.Background())
	return &RedisEventBus{
		client: client,
		ctx:    ctx,
		cancel: cancel,
	}
}

// Publish publishes an event to a Redis Stream (XADD).
func (r *RedisEventBus) Publish(ctx context.Context, stream string, event *Event) error {
	if event.ID == "" {
		event.ID = uuid.New().String()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("failed to marshal event: %w", err)
	}

	values := map[string]interface{}{
		"event_id":   event.ID,
		"event_type": event.Type,
		"data":       string(data),
	}

	args := &redis.XAddArgs{
		Stream: stream,
		Values: values,
	}

	_, err = r.client.XAdd(ctx, args).Result()
	if err != nil {
		return fmt.Errorf("failed to XADD event to stream %s: %w", stream, err)
	}

	return nil
}

// Subscribe starts a consumer group listener for a Redis stream in a background goroutine.
func (r *RedisEventBus) Subscribe(ctx context.Context, stream string, group string, consumer string, handler EventHandler) error {
	// Ensure consumer group exists
	err := r.client.XGroupCreateMkStream(ctx, stream, group, "0").Err()
	if err != nil && !isBUSYGROUPError(err) {
		return fmt.Errorf("failed to create consumer group %s on stream %s: %w", group, stream, err)
	}

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()

		for {
			select {
			case <-r.ctx.Done():
				return
			case <-ctx.Done():
				return
			default:
				// Read new messages with blocking wait (2 seconds)
				entries, err := r.client.XReadGroup(ctx, &redis.XReadGroupArgs{
					Group:    group,
					Consumer: consumer,
					Streams:  []string{stream, ">"},
					Count:    10,
					Block:    2 * time.Second,
				}).Result()

				if err != nil {
					if errors.Is(err, redis.Nil) || errors.Is(err, context.Canceled) {
						continue
					}
					// Backoff on connection error before retrying
					time.Sleep(1 * time.Second)
					continue
				}

				for _, streamResult := range entries {
					for _, msg := range streamResult.Messages {
						eventData, ok := msg.Values["data"].(string)
						if !ok {
							continue
						}

						var evt Event
						if err := json.Unmarshal([]byte(eventData), &evt); err != nil {
							continue
						}

						// Handle event
						if err := handler(ctx, &evt); err == nil {
							// Acknowledge message upon successful processing
							_ = r.client.XAck(ctx, stream, group, msg.ID).Err()
						}
					}
				}
			}
		}
	}()

	return nil
}

// Close gracefully stops subscribers and waits for goroutines to finish.
func (r *RedisEventBus) Close() error {
	if r.cancel != nil {
		r.cancel()
	}
	r.wg.Wait()
	return nil
}

func isBUSYGROUPError(err error) bool {
	return err != nil && (err.Error() == "BUSYGROUP Consumer Group name already exists" || errors.Is(err, redis.Nil))
}

// -----------------------------------------------------------------------------
// In-Memory Fallback Implementation
// -----------------------------------------------------------------------------

// InMemoryEventBus provides an in-memory event publisher/subscriber for local testing or offline dev.
type InMemoryEventBus struct {
	mu          sync.RWMutex
	subscribers map[string][]EventHandler
	closed      bool
}

// NewInMemoryEventBus initializes an in-memory fallback event bus.
func NewInMemoryEventBus() *InMemoryEventBus {
	return &InMemoryEventBus{
		subscribers: make(map[string][]EventHandler),
	}
}

// Publish broadcasts the event asynchronously to all registered in-memory handlers for the given stream.
func (m *InMemoryEventBus) Publish(ctx context.Context, stream string, event *Event) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.closed {
		return errors.New("event bus is closed")
	}

	if event.ID == "" {
		event.ID = uuid.New().String()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	handlers, exists := m.subscribers[stream]
	if !exists || len(handlers) == 0 {
		return nil
	}

	for _, handler := range handlers {
		h := handler
		go func() {
			_ = h(ctx, event)
		}()
	}

	return nil
}

// Subscribe registers an in-memory handler for a given stream topic.
func (m *InMemoryEventBus) Subscribe(ctx context.Context, stream string, group string, consumer string, handler EventHandler) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return errors.New("event bus is closed")
	}

	m.subscribers[stream] = append(m.subscribers[stream], handler)
	return nil
}

// Close closes the in-memory bus.
func (m *InMemoryEventBus) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	return nil
}
