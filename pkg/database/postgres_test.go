package database

import (
	"context"
	"testing"
	"time"
)

func TestPostgresConnection(t *testing.T) {
	cfg := DefaultPostgresConfig()
	cfg.Host = "127.0.0.1"
	cfg.Port = 5435

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	pg, err := NewPostgresDB(ctx, cfg)
	if err != nil {
		t.Skipf("Skipping integration test: PostgreSQL database server not reachable: %v", err)
	}
	defer pg.Close()

	if err := pg.Ping(ctx); err != nil {
		t.Skipf("Skipping integration test: Failed to ping postgres: %v", err)
	}

	t.Log("PostgreSQL Connection SUCCESS!")
}
