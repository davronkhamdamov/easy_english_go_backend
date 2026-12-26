package database

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisConfig holds configuration parameters for the Redis client pool.
type RedisConfig struct {
	URL                string        `json:"-"`
	Addr               string        `json:"addr"`
	Username           string        `json:"username"`
	Password           string        `json:"-"`
	DB                 int           `json:"db"`
	TLS                bool          `json:"tls"`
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
		URL:                getEnvOrDefault("REDIS_URL", ""),
		Addr:               getEnvOrDefault("REDIS_ADDR", "localhost:6379"),
		Username:           getEnvOrDefault("REDIS_USERNAME", ""),
		Password:           getEnvOrDefault("REDIS_PASSWORD", ""),
		DB:                 getEnvIntOrDefault("REDIS_DB", 0),
		TLS:                getEnvBoolOrDefault("REDIS_TLS", false),
		PoolSize:           getEnvIntOrDefault("REDIS_POOL_SIZE", 20),
		MinIdleConns:       getEnvIntOrDefault("REDIS_MIN_IDLE_CONNS", 5),
		MaxRetries:         getEnvIntOrDefault("REDIS_MAX_RETRIES", 3),
		DialTimeout:        getEnvDurationOrDefault("REDIS_DIAL_TIMEOUT", 5*time.Second),
		ReadTimeout:        getEnvDurationOrDefault("REDIS_READ_TIMEOUT", 3*time.Second),
		WriteTimeout:       getEnvDurationOrDefault("REDIS_WRITE_TIMEOUT", 3*time.Second),
		HealthCheckTimeout: getEnvDurationOrDefault("REDIS_HEALTH_CHECK_TIMEOUT", 2*time.Second),
	}
}

// Options builds go-redis client options. REDIS_URL takes precedence over the
// individual REDIS_* settings, and rediss:// URLs enable TLS automatically.
// TLS connections verify the server certificate against the system roots.
func (c RedisConfig) Options() (*redis.Options, error) {
	var opts *redis.Options
	if c.URL != "" {
		parsed, err := redis.ParseURL(c.URL)
		if err != nil {
			return nil, fmt.Errorf("invalid REDIS_URL: %w", err)
		}
		opts = parsed
	} else {
		opts = &redis.Options{
			Addr:     c.Addr,
			Username: c.Username,
			Password: c.Password,
			DB:       c.DB,
		}
		if c.TLS {
			opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		}
	}

	if c.PoolSize > 0 {
		opts.PoolSize = c.PoolSize
	}
	if c.MinIdleConns > 0 {
		opts.MinIdleConns = c.MinIdleConns
	}
	if c.MaxRetries > 0 {
		opts.MaxRetries = c.MaxRetries
	}
	if c.DialTimeout > 0 {
		opts.DialTimeout = c.DialTimeout
	}
	if c.ReadTimeout > 0 {
		opts.ReadTimeout = c.ReadTimeout
	}
	if c.WriteTimeout > 0 {
		opts.WriteTimeout = c.WriteTimeout
	}

	if opts.TLSConfig != nil {
		if opts.TLSConfig.MinVersion == 0 {
			opts.TLSConfig.MinVersion = tls.VersionTLS12
		}
		if opts.TLSConfig.ServerName == "" {
			if host, _, err := net.SplitHostPort(opts.Addr); err == nil {
				opts.TLSConfig.ServerName = host
			}
		}
	}

	return opts, nil
}

// RedisClient wraps the go-redis client.
type RedisClient struct {
	client *redis.Client
	cfg    RedisConfig
}

// NewRedisClient creates and validates a new Redis connection pool.
func NewRedisClient(ctx context.Context, cfg RedisConfig) (*RedisClient, error) {
	opts, err := cfg.Options()
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(opts)

	pingCtx, cancel := context.WithTimeout(ctx, cfg.HealthCheckTimeout)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("failed to ping redis server at %s: %w", opts.Addr, err)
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
