package server

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"easy/internal/notification"
	"easy/internal/user"
	"easy/pkg/database"
)

// initRepositories initializes the user and notification stores. When
// NEO4J_URI is set (the VPS Aura deployment), both stores use Neo4j. Otherwise
// the existing PostgreSQL path is used, with the same independent memory
// fallbacks for development.
func (r *Router) initRepositories() (user.UserRepository, notification.Repository) {
	neoCfg := database.DefaultNeo4jConfig()
	if neoCfg.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), neoCfg.HealthCheckTimeout)
		defer cancel()

		neoDB, err := database.NewNeo4jDB(ctx, neoCfg)
		if err == nil {
			neoUserRepo := user.NewNeo4jRepository(neoDB)
			neoNotifRepo := notification.NewNeo4jRepository(neoDB)
			userErr := neoUserRepo.InitSchema(ctx, r.Config.Env == "development")
			notifErr := neoNotifRepo.InitSchema(ctx)
			if userErr == nil && notifErr == nil {
				slog.Info("Neo4j Aura connected and user/notification schema initialized successfully")
				return neoUserRepo, neoNotifRepo
			}
			slog.Error("Neo4j schema initialization failed",
				slog.Any("user_error", userErr),
				slog.Any("notification_error", notifErr),
			)
		} else {
			slog.Error("Neo4j Aura connection failed", slog.String("error", err.Error()))
		}
		if r.Config.Env == "production" {
			return nil, nil
		}
		slog.Warn("Neo4j is unavailable in development; falling back to PostgreSQL or memory stores")
	}

	// PostgreSQL production database initialization with explicit environment controls
	pgCfg := database.DefaultPostgresConfig()
	if host := os.Getenv("POSTGRES_HOST"); host != "" {
		pgCfg.Host = host
	} else {
		pgCfg.Host = "127.0.0.1"
	}
	if portStr := os.Getenv("POSTGRES_PORT"); portStr != "" {
		if p, err := strconv.Atoi(portStr); err == nil {
			pgCfg.Port = p
		}
	} else {
		pgCfg.Port = 5435
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var userRepo user.UserRepository
	var notifRepo notification.Repository = notification.NewMemoryRepository()

	pgDB, err := database.NewPostgresDB(ctx, pgCfg)
	if err == nil {
		pgUserRepo := user.NewPostgresRepository(pgDB.DB())
		if initErr := pgUserRepo.InitSchema(ctx, r.Config.Env == "development"); initErr == nil {
			userRepo = pgUserRepo
			slog.Info("PostgreSQL database connected and user schema initialized successfully")
		} else {
			if r.Config.Env == "production" {
				slog.Error("CRITICAL: PostgreSQL user schema init failed in production mode", slog.String("error", initErr.Error()))
			} else {
				slog.Warn("PostgreSQL user schema init failed in development mode, falling back to MemoryRepository", slog.String("error", initErr.Error()))
			}
			userRepo = user.NewMemoryRepository()
		}

		pgNotifRepo := notification.NewPostgresRepository(pgDB.DB())
		if initErr := pgNotifRepo.InitSchema(ctx); initErr == nil {
			notifRepo = pgNotifRepo
			slog.Info("PostgreSQL notification schema initialized successfully (device_tokens, notifications, job_tasks)")
		} else {
			slog.Warn("PostgreSQL notification schema init failed, falling back to MemoryRepository", slog.String("error", initErr.Error()))
		}
	} else {
		if r.Config.Env == "production" {
			slog.Error("CRITICAL: PostgreSQL connection failed in production mode", slog.String("error", err.Error()))
		} else {
			slog.Warn("PostgreSQL connection failed in development mode, falling back to MemoryRepository", slog.String("error", err.Error()))
		}
		userRepo = user.NewMemoryRepository()
	}

	if r.Config.Env == "production" {
		if _, ok := userRepo.(*user.PostgresRepository); !ok {
			return nil, nil
		}
		if _, ok := notifRepo.(*notification.PostgresRepository); !ok {
			return nil, nil
		}
	}
	return userRepo, notifRepo
}
