package database

import (
	"context"
	"testing"
	"time"
)

func TestRedisConnection(t *testing.T) {
	cfg := DefaultRedisConfig()
	cfg.Addr = "127.0.0.1:6380"

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	rdb, err := NewRedisClient(ctx, cfg)
	if err != nil {
		t.Skipf("Skipping integration test: Redis server not reachable: %v", err)
	}
	defer rdb.Close()

	if err := rdb.Ping(ctx); err != nil {
		t.Skipf("Skipping integration test: Failed to ping redis: %v", err)
	}

	t.Log("Redis Connection SUCCESS!")
}
