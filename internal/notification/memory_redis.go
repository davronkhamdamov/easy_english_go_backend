package notification

import (
	"context"
	"errors"
	"sync"
	"time"
)

// MemoryRedisClient is a thread-safe, in-memory implementation of RedisClient.
// It provides full queue, scheduled ZSET, and hash map operations for testing and standalone operation.
type MemoryRedisClient struct {
	mu        sync.RWMutex
	lists     map[string][][]byte
	hashes    map[string]map[string][]byte
	zsets     map[string]map[string]float64
	notifyChs map[string]chan struct{}
}

// NewMemoryRedisClient instantiates a new in-memory Redis simulator.
func NewMemoryRedisClient() *MemoryRedisClient {
	return &MemoryRedisClient{
		lists:     make(map[string][][]byte),
		hashes:    make(map[string]map[string][]byte),
		zsets:     make(map[string]map[string]float64),
		notifyChs: make(map[string]chan struct{}),
	}
}

func (m *MemoryRedisClient) getNotifyChan(key string) chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch, ok := m.notifyChs[key]
	if !ok {
		ch = make(chan struct{}, 100)
		m.notifyChs[key] = ch
	}
	return ch
}

func (m *MemoryRedisClient) RPush(ctx context.Context, key string, values ...[]byte) error {
	m.mu.Lock()
	m.lists[key] = append(m.lists[key], values...)
	m.mu.Unlock()

	ch := m.getNotifyChan(key)
	select {
	case ch <- struct{}{}:
	default:
	}
	return nil
}

func (m *MemoryRedisClient) LPop(ctx context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list, ok := m.lists[key]
	if !ok || len(list) == 0 {
		return nil, errors.New("redis: nil")
	}
	val := list[0]
	m.lists[key] = list[1:]
	return val, nil
}

func (m *MemoryRedisClient) BLPop(ctx context.Context, timeout time.Duration, keys ...string) (string, []byte, error) {
	deadline := time.Now().Add(timeout)
	if timeout == 0 {
		deadline = time.Now().Add(365 * 24 * time.Hour) // long wait
	}

	for {
		for _, key := range keys {
			val, err := m.LPop(ctx, key)
			if err == nil {
				return key, val, nil
			}
		}

		select {
		case <-ctx.Done():
			return "", nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
			if time.Now().After(deadline) {
				return "", nil, errors.New("redis: nil")
			}
		}
	}
}

func (m *MemoryRedisClient) ZAdd(ctx context.Context, key string, score float64, member string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.zsets[key]; !ok {
		m.zsets[key] = make(map[string]float64)
	}
	m.zsets[key][member] = score
	return nil
}

func (m *MemoryRedisClient) ZRangeByScoreWithScores(ctx context.Context, key string, min, max float64, offset, count int64) ([]ZMember, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	zset, ok := m.zsets[key]
	if !ok {
		return []ZMember{}, nil
	}

	var results []ZMember
	for member, score := range zset {
		if score >= min && score <= max {
			results = append(results, ZMember{Member: member, Score: score})
		}
	}

	// Sort by score
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[i].Score > results[j].Score {
				results[i], results[j] = results[j], results[i]
			}
		}
	}

	if offset >= int64(len(results)) {
		return []ZMember{}, nil
	}

	end := offset + count
	if count < 0 || end > int64(len(results)) {
		end = int64(len(results))
	}

	return results[offset:end], nil
}

func (m *MemoryRedisClient) ZRem(ctx context.Context, key string, members ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if zset, ok := m.zsets[key]; ok {
		for _, member := range members {
			delete(zset, member)
		}
	}
	return nil
}

func (m *MemoryRedisClient) HSet(ctx context.Context, key, field string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.hashes[key]; !ok {
		m.hashes[key] = make(map[string][]byte)
	}
	m.hashes[key][field] = value
	return nil
}

func (m *MemoryRedisClient) HGet(ctx context.Context, key, field string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if hash, ok := m.hashes[key]; ok {
		if val, ok := hash[field]; ok {
			return val, nil
		}
	}
	return nil, errors.New("redis: nil")
}

func (m *MemoryRedisClient) HDel(ctx context.Context, key string, fields ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if hash, ok := m.hashes[key]; ok {
		for _, f := range fields {
			delete(hash, f)
		}
	}
	return nil
}

func (m *MemoryRedisClient) LLen(ctx context.Context, key string) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if list, ok := m.lists[key]; ok {
		return int64(len(list)), nil
	}
	return 0, nil
}

func (m *MemoryRedisClient) removeListEntry(key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.lists[key]
	for i, item := range list {
		if string(item) == value {
			m.lists[key] = append(list[:i], list[i+1:]...)
			return
		}
	}
}
