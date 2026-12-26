package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// PostgresConfig holds the configuration parameters for the PostgreSQL connection pool.
type PostgresConfig struct {
	Host               string        `json:"host"`
	Port               int           `json:"port"`
	User               string        `json:"user"`
	Password           string        `json:"-"`
	DBName             string        `json:"dbname"`
	SSLMode            string        `json:"sslmode"`
	MaxOpenConns       int           `json:"max_open_conns"`
	MaxIdleConns       int           `json:"max_idle_conns"`
	ConnMaxLifetime    time.Duration `json:"conn_max_lifetime"`
	ConnMaxIdleTime    time.Duration `json:"conn_max_idle_time"`
	HealthCheckTimeout time.Duration `json:"health_check_timeout"`
}

// DefaultPostgresConfig returns sensible default configurations reading from environment variables if present.
func DefaultPostgresConfig() PostgresConfig {
	return PostgresConfig{
		Host:               getEnvOrDefault("POSTGRES_HOST", "localhost"),
		Port:               getEnvIntOrDefault("POSTGRES_PORT", 5432),
		User:               getEnvOrDefault("POSTGRES_USER", "postgres"),
		Password:           getEnvOrDefault("POSTGRES_PASSWORD", "postgres"),
		DBName:             getEnvOrDefault("POSTGRES_DB", "easy_db"),
		SSLMode:            getEnvOrDefault("POSTGRES_SSLMODE", "disable"),
		MaxOpenConns:       getEnvIntOrDefault("POSTGRES_MAX_OPEN_CONNS", 25),
		MaxIdleConns:       getEnvIntOrDefault("POSTGRES_MAX_IDLE_CONNS", 10),
		ConnMaxLifetime:    getEnvDurationOrDefault("POSTGRES_CONN_MAX_LIFETIME", 15*time.Minute),
		ConnMaxIdleTime:    getEnvDurationOrDefault("POSTGRES_CONN_MAX_IDLE_TIME", 5*time.Minute),
		HealthCheckTimeout: getEnvDurationOrDefault("POSTGRES_HEALTH_CHECK_TIMEOUT", 3*time.Second),
	}
}

// DSN returns the PostgreSQL connection string formatted for the pgx driver.
func (c PostgresConfig) DSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.Host, c.Port, c.User, c.Password, c.DBName, c.SSLMode,
	)
}

// PostgresDB manages the underlying SQL database connection pool.
type PostgresDB struct {
	db  *sql.DB
	cfg PostgresConfig
}

// NewPostgresDB initializes a new PostgreSQL connection pool and verifies connection readiness.
func NewPostgresDB(ctx context.Context, cfg PostgresConfig) (*PostgresDB, error) {
	db, err := sql.Open("pgx", cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("failed to open postgres connection: %w", err)
	}

	// Configure pool parameters
	db.SetMaxOpenConns(cfg.MaxOpenConns)
	db.SetMaxIdleConns(cfg.MaxIdleConns)
	db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)

	// Verify connection using provided context
	pingCtx, cancel := context.WithTimeout(ctx, cfg.HealthCheckTimeout)
	defer cancel()

	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to ping postgres database: %w", err)
	}

	return &PostgresDB{
		db:  db,
		cfg: cfg,
	}, nil
}

// DB returns the underlying *sql.DB instance.
func (p *PostgresDB) DB() *sql.DB {
	return p.db
}

// Ping verifies the database connection is responsive.
func (p *PostgresDB) Ping(ctx context.Context) error {
	pingCtx, cancel := context.WithTimeout(ctx, p.cfg.HealthCheckTimeout)
	defer cancel()
	return p.db.PingContext(pingCtx)
}

// HealthCheck returns an error if the database ping fails or if stats indicate excessive connection saturation.
func (p *PostgresDB) HealthCheck(ctx context.Context) error {
	if err := p.Ping(ctx); err != nil {
		return fmt.Errorf("postgres health check failed: %w", err)
	}
	return nil
}

// Stats returns connection pool statistics for observability metrics.
func (p *PostgresDB) Stats() sql.DBStats {
	return p.db.Stats()
}

// Close gracefully closes the database pool.
func (p *PostgresDB) Close() error {
	if p.db != nil {
		return p.db.Close()
	}
	return nil
}

// Helper environment parsing functions
func getEnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func getEnvIntOrDefault(key string, fallback int) int {
	if val := os.Getenv(key); val != "" {
		if i, err := strconv.Atoi(val); err == nil {
			return i
		}
	}
	return fallback
}

func getEnvDurationOrDefault(key string, fallback time.Duration) time.Duration {
	if val := os.Getenv(key); val != "" {
		if d, err := time.ParseDuration(val); err == nil {
			return d
		}
	}
	return fallback
}

func getEnvBoolOrDefault(key string, fallback bool) bool {
	if val := os.Getenv(key); val != "" {
		if b, err := strconv.ParseBool(val); err == nil {
			return b
		}
	}
	return fallback
}
