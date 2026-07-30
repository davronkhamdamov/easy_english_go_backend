package database

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisConfig holds configuration parameters for the Redis client pool.
type RedisConfig struct {
	Addr               string        `json:"addr"`
	Password           string        `json:"-"`
	DB                 int           `json:"db"`
	PoolSize           int           `json:"pool_size"`
	MinIdleConns       int           `json:"min_idle_conns"`
	MaxRetries         int           `json:"max_retries"`
	DialTimeout        time.Duration `json:"dial_timeout"`
	ReadTimeout        time.Duration `json:"read_timeout"`
	WriteTimeout       time.Duration `json:"write_timeout"`
	HealthCheckTimeout time.Duration `json:"health_check_timeout"`
}

// DefaultRedisConfig returns sensible default settings, pulling from env if present.
func DefaultRedisConfig() RedisConfig {
	return RedisConfig{
		Addr:               getEnvOrDefault("REDIS_ADDR", "localhost:6379"),
		Password:           getEnvOrDefault("REDIS_PASSWORD", ""),
		DB:                 getEnvIntOrDefault("REDIS_DB", 0),
		PoolSize:           getEnvIntOrDefault("REDIS_POOL_SIZE", 20),
		MinIdleConns:       getEnvIntOrDefault("REDIS_MIN_IDLE_CONNS", 5),
		MaxRetries:         getEnvIntOrDefault("REDIS_MAX_RETRIES", 3),
		DialTimeout:        getEnvDurationOrDefault("REDIS_DIAL_TIMEOUT", 5*time.Second),
		ReadTimeout:        getEnvDurationOrDefault("REDIS_READ_TIMEOUT", 3*time.Second),
		WriteTimeout:       getEnvDurationOrDefault("REDIS_WRITE_TIMEOUT", 3*time.Second),
		HealthCheckTimeout: getEnvDurationOrDefault("REDIS_HEALTH_CHECK_TIMEOUT", 2*time.Second),
	}
}

// RedisClient wraps the go-redis client.
type RedisClient struct {
	client *redis.Client
	cfg    RedisConfig
}

// NewRedisClient creates and validates a new Redis connection pool.
func NewRedisClient(ctx context.Context, cfg RedisConfig) (*RedisClient, error) {
	client := redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		PoolSize:     cfg.PoolSize,
		MinIdleConns: cfg.MinIdleConns,
		MaxRetries:   cfg.MaxRetries,
		DialTimeout:  cfg.DialTimeout,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
	})

	pingCtx, cancel := context.WithTimeout(ctx, cfg.HealthCheckTimeout)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("failed to ping redis server at %s: %w", cfg.Addr, err)
	}

	return &RedisClient{
		client: client,
		cfg:    cfg,
	}, nil
}

// Client returns the underlying *redis.Client.
func (r *RedisClient) Client() *redis.Client {
	return r.client
}

// Ping verifies connectivity to the Redis instance.
func (r *RedisClient) Ping(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, r.cfg.HealthCheckTimeout)
	defer cancel()
	return r.client.Ping(pingCtx).Err()
}

// HealthCheck verifies that Redis responds to a PING command.
func (r *RedisClient) HealthCheck(ctx context.Context) error {
	if err := r.Ping(ctx); err != nil {
		return fmt.Errorf("redis health check failed: %w", err)
	}
	return nil
}

// PoolStats returns connection pool utilization statistics.
func (r *RedisClient) PoolStats() *redis.PoolStats {
	return r.client.PoolStats()
}

// Close gracefully closes the Redis client connection pool.
func (r *RedisClient) Close() error {
	if r.client != nil {
		return r.client.Close()
	}
	return nil
}
