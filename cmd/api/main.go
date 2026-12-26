package main

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	_ "easy/docs"
	"easy/internal/server"
	"easy/pkg/database"
)

// @title           Easy English API Gateway
// @version         1.0
// @description     High-performance API Gateway and Backend Services for Easy English Platform.
// @termsOfService  http://swagger.io/terms/

// @contact.name   Easy English API Support
// @contact.email  support@easyenglish.com

// @license.name  Apache 2.0
// @license.url   http://www.apache.org/licenses/LICENSE-2.0.html

// @host      localhost:8080
// @BasePath  /

// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Type 'Bearer ' followed by a valid JWT token.

func main() {
	// Automatically load .env file if present in workspace root
	loadEnvFile(".env")

	// Initialize structured JSON logger
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	// Load configuration from environment variables or sensible defaults
	cfg := loadConfig()
	if cfg.Env == "production" {
		if len(cfg.JWTSecret) < 32 || cfg.JWTSecret == server.DefaultConfig().JWTSecret {
			logger.Error("Set a unique production JWT_SECRET of at least 32 characters")
			os.Exit(1)
		}
		if os.Getenv("GATEWAY_SECRET") == "" || (os.Getenv("REDIS_ADDR") == "" && os.Getenv("REDIS_URL") == "") {
			logger.Error("GATEWAY_SECRET and REDIS_URL (or REDIS_ADDR) are required in production")
			os.Exit(1)
		}
		if _, err := database.DefaultRedisConfig().Options(); err != nil {
			logger.Error("Invalid Redis configuration", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}

	logger.Info("Initializing Go API Server...",
		slog.String("env", cfg.Env),
		slog.String("port", cfg.Port),
		slog.Float64("rate_limit_rps", cfg.RateLimitRPS),
	)

	// Create router instance and configure routes + middleware
	router := server.NewRouter(cfg, logger)
	handler := router.SetupRoutes()

	// Initialize HTTP server with explicit timeouts for production safety
	addr := net.JoinHostPort(os.Getenv("BIND_HOST"), cfg.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	// Listen for OS signals (SIGINT, SIGTERM) for graceful shutdown
	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, os.Interrupt, syscall.SIGTERM)

	// Start API server in background goroutine
	go func() {
		logger.Info(fmt.Sprintf("API Server active and listening on %s", addr))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("API Server failed unexpectedly", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	// Block until signal received
	sig := <-stopChan
	logger.Info("Signal received, initiating graceful server shutdown...", slog.String("signal", sig.String()))

	// Context with timeout for server shutdown drain
	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("Server forced to shutdown prematurely", slog.String("error", err.Error()))
		os.Exit(1)
	}

	logger.Info("API Server shutdown completed cleanly")
}

// loadEnvFile reads KEY=VALUE pairs from a .env file and sets environment variables if unset.
func loadEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		val = strings.Trim(val, `"'`)

		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}

// loadConfig reads server parameters from environment variables with fallback defaults.
func loadConfig() *server.Config {
	cfg := server.DefaultConfig()

	if port := os.Getenv("PORT"); port != "" {
		cfg.Port = port
	}
	if env := os.Getenv("ENV"); env != "" {
		cfg.Env = env
	}
	if secret := os.Getenv("JWT_SECRET"); secret != "" {
		cfg.JWTSecret = secret
	}
	if rpsStr := os.Getenv("RATE_LIMIT_RPS"); rpsStr != "" {
		if rps, err := strconv.ParseFloat(rpsStr, 64); err == nil {
			cfg.RateLimitRPS = rps
		}
	}
	if burstStr := os.Getenv("RATE_LIMIT_BURST"); burstStr != "" {
		if burst, err := strconv.Atoi(burstStr); err == nil {
			cfg.RateLimitBurst = burst
		}
	}

	return cfg
}
