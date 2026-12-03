package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	httpSwagger "github.com/swaggo/http-swagger/v2"

	"easy/internal/audit"
	"easy/internal/notification"
	"easy/internal/user"
)

// ContextKey is a custom type for context keys to prevent key collisions.
type ContextKey string

const (
	UserIDKey    ContextKey = "userID"
	UserRoleKey  ContextKey = "userRole"
	ClaimsKey    ContextKey = "claims"
	RequestIDKey ContextKey = "requestID"
)

// Config holds the server and middleware configuration.
type Config struct {
	Port               string        `json:"port"`
	Env                string        `json:"env"`
	JWTSecret          string        `json:"jwt_secret"`
	RateLimitRPS       float64       `json:"rate_limit_rps"`
	RateLimitBurst     int           `json:"rate_limit_burst"`
	CORSAllowedOrigins []string      `json:"cors_allowed_origins"`
	ReadTimeout        time.Duration `json:"read_timeout"`
	WriteTimeout       time.Duration `json:"write_timeout"`
	IdleTimeout        time.Duration `json:"idle_timeout"`
	ShutdownTimeout    time.Duration `json:"shutdown_timeout"`
	DefaultAIProvider  string        `json:"default_ai_provider"`
}

// DefaultConfig returns reasonable defaults for initial server setup.
func DefaultConfig() *Config {
	return &Config{
		Port:               "8080",
		Env:                "development",
		JWTSecret:          "super-secret-jwt-key-change-in-production",
		RateLimitRPS:       10.0,
		RateLimitBurst:     20,
		CORSAllowedOrigins: []string{"*"},
		ReadTimeout:        15 * time.Second,
		WriteTimeout:       15 * time.Second,
		IdleTimeout:        60 * time.Second,
		ShutdownTimeout:    10 * time.Second,
		DefaultAIProvider:  "gemini",
	}
}

// Router wraps http.ServeMux alongside server configuration and structured logger.
type Router struct {
	Mux            *http.ServeMux
	Config         *Config
	Logger         *slog.Logger
	UserHandler    *user.UserHandler
	deliveredCount int64
	failedCount    int64
}

// NewRouter creates and initializes a new Router instance.
func NewRouter(cfg *Config, logger *slog.Logger) *Router {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &Router{
		Mux:    http.NewServeMux(),
		Config: cfg,
		Logger: logger,
	}
}

// SetupRoutes registers system routes and wraps the router in middleware stack.
func (r *Router) SetupRoutes() http.Handler {
	userRepo, notifRepo := r.initRepositories()

	// 1. Notification Infrastructure Service & Handlers
	redisClient := notification.NewMemoryRedisClient()
	queueCfg := notification.DefaultQueueConfig()
	queueWorker := notification.NewQueueWorker(redisClient, queueCfg)

	fcmCfg := notification.DefaultFCMConfig()
	fcmProvider, err := notification.NewFCMProvider(fcmCfg)
	if err != nil {
		slog.Warn("FCM Provider initialization warning", slog.String("error", err.Error()))
	}

	notifService := notification.NewNotificationService(notifRepo, queueWorker, nil, fcmProvider)
	_ = queueWorker.Start(context.Background())

	notifHandler := notification.NewHandler(notifService, queueWorker)
	notifHandler.RegisterRoutes(r.Mux, r.JWTAuthMiddleware)

	// 2. User Authentication & Identity Domain Service & Handlers
	userService := user.NewUserService(userRepo, user.DefaultServiceConfig(r.Config.JWTSecret), notifService)
	r.UserHandler = user.NewUserHandler(userService)
	r.UserHandler.RegisterRoutes(r.Mux)

	// 3. Audit Log & Gateway Telemetry Domain Service & Handlers
	auditRepo := audit.NewMemoryRepository()
	auditService := audit.NewAuditService(auditRepo)
	auditHandler := audit.NewHandler(auditService)
	auditHandler.RegisterRoutes(r.Mux, r.JWTAuthMiddleware)

	// 4. Reverse Proxy for Upstream Educational & AI Microservices (Django DRF / AI Engine)
	proxyHandler := NewProxyHandler(r.Logger)
	proxyHandler.RegisterRoutes(r.Mux, r.OptionalJWTAuthMiddleware)

	// Gateway Infrastructure Endpoints
	r.Mux.HandleFunc("GET /health", r.handleHealthCheck)
	r.Mux.HandleFunc("GET /api/v1/ping", r.handlePing)

	// Swagger UI Documentation Endpoint
	r.Mux.Handle("/swagger/", httpSwagger.Handler(
		httpSwagger.URL("/swagger/doc.json"),
	))

	// Global Middleware Pipeline (Outer to Inner: Request Logging -> CORS -> Rate Limiting)
	var handler http.Handler = r.Mux
	handler = r.RateLimiterMiddleware(handler)
	handler = r.CORSMiddleware(handler)
	handler = r.RequestLoggingMiddleware(handler)

	return handler
}
