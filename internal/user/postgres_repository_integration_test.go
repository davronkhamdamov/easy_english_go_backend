package user

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestPostgresCreateHonorsDeletionTombstone(t *testing.T) {
	repo := testPostgresRepository(t)
	ctx := t.Context()
	account := &User{ID: "review-id", Email: "review@example.test", Role: "user", IsActive: true}
	if err := repo.Create(ctx, account); err != nil {
		t.Fatalf("create valid account: %v", err)
	}
	if _, err := repo.db.ExecContext(ctx, "INSERT INTO deleted_user_ids VALUES ($1, CURRENT_TIMESTAMP + INTERVAL '1 day')", "deleted-id"); err != nil {
		t.Fatal(err)
	}
	deleted := &User{ID: "deleted-id", Email: "deleted@example.test", Role: "user", IsActive: true}
	if err := repo.Create(ctx, deleted); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("create tombstoned account: got %v, want %v", err, ErrUnauthorized)
	}
}

func TestPostgresEditProfileWithAvatar(t *testing.T) {
	testEditProfileWithAvatar(t, testPostgresRepository(t))
}

func testPostgresRepository(t *testing.T) *PostgresRepository {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to exercise PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	ddl := strings.ReplaceAll(SchemaDDL, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE")
	if _, err := db.ExecContext(ctx, ddl); err != nil {
		t.Fatal(err)
	}
	return NewPostgresRepository(db)
}
