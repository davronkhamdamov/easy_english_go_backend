package database

import (
	"context"
	"testing"
	"time"
)

func setRedisTestEnv(t *testing.T, values map[string]string) {
	t.Helper()
	keys := []string{
		"REDIS_URL", "REDIS_ADDR", "REDIS_USERNAME", "REDIS_PASSWORD",
		"REDIS_DB", "REDIS_TLS", "REDIS_POOL_SIZE", "REDIS_MIN_IDLE_CONNS",
		"REDIS_MAX_RETRIES", "REDIS_DIAL_TIMEOUT", "REDIS_READ_TIMEOUT",
		"REDIS_WRITE_TIMEOUT",
	}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	for key, value := range values {
		t.Setenv(key, value)
	}
}

func TestRedisConfigOptionsFromURL(t *testing.T) {
	setRedisTestEnv(t, map[string]string{
		"REDIS_URL":  "rediss://default:s3cret@redis-12345.example.cloud:12345/2",
		"REDIS_ADDR": "127.0.0.1:6379",
	})

	opts, err := DefaultRedisConfig().Options()
	if err != nil {
		t.Fatalf("Options() error = %v", err)
	}
	if opts.Addr != "redis-12345.example.cloud:12345" {
		t.Fatalf("Addr = %q", opts.Addr)
	}
	if opts.Username != "default" {
		t.Fatalf("Username = %q", opts.Username)
	}
	if opts.Password != "s3cret" {
		t.Fatalf("Password = %q", opts.Password)
	}
	if opts.DB != 2 {
		t.Fatalf("DB = %d", opts.DB)
	}
	if opts.TLSConfig == nil {
		t.Fatal("TLSConfig is nil for rediss:// URL")
	}
	if opts.TLSConfig.ServerName != "redis-12345.example.cloud" {
		t.Fatalf("TLSConfig.ServerName = %q", opts.TLSConfig.ServerName)
	}
	if opts.PoolSize != 20 || opts.MinIdleConns != 5 {
		t.Fatalf("pool settings = (%d, %d), want (20, 5)", opts.PoolSize, opts.MinIdleConns)
	}
}

func TestRedisConfigOptionsPlainURL(t *testing.T) {
	setRedisTestEnv(t, map[string]string{
		"REDIS_URL": "redis://user:pass@127.0.0.1:6379/0",
	})

	opts, err := DefaultRedisConfig().Options()
	if err != nil {
		t.Fatalf("Options() error = %v", err)
	}
	if opts.TLSConfig != nil {
		t.Fatal("TLSConfig is non-nil for redis:// URL")
	}
	if opts.Username != "user" || opts.Password != "pass" {
		t.Fatalf("credentials = (%q, %q)", opts.Username, opts.Password)
	}
}

func TestRedisConfigOptionsAddrWithTLS(t *testing.T) {
	setRedisTestEnv(t, map[string]string{
		"REDIS_ADDR":     "redis-12345.example.cloud:12345",
		"REDIS_USERNAME": "default",
		"REDIS_PASSWORD": "pw",
		"REDIS_TLS":      "true",
		"REDIS_DB":       "1",
	})

	opts, err := DefaultRedisConfig().Options()
	if err != nil {
		t.Fatalf("Options() error = %v", err)
	}
	if opts.Addr != "redis-12345.example.cloud:12345" || opts.Username != "default" || opts.Password != "pw" || opts.DB != 1 {
		t.Fatalf("unexpected options: addr=%q user=%q db=%d", opts.Addr, opts.Username, opts.DB)
	}
	if opts.TLSConfig == nil {
		t.Fatal("TLSConfig is nil with REDIS_TLS=true")
	}
	if opts.TLSConfig.ServerName != "redis-12345.example.cloud" {
		t.Fatalf("TLSConfig.ServerName = %q", opts.TLSConfig.ServerName)
	}
}

func TestRedisConfigOptionsInvalidURL(t *testing.T) {
	setRedisTestEnv(t, map[string]string{
		"REDIS_URL": "http://not-redis",
	})

	if _, err := DefaultRedisConfig().Options(); err == nil {
		t.Fatal("Options() error = nil for invalid REDIS_URL")
	}
}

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
