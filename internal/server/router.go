package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	httpSwagger "github.com/swaggo/http-swagger/v2"

	"easy/internal/audit"
	"easy/internal/notification"
	"easy/internal/user"
	"easy/pkg/database"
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
		if initErr := pgUserRepo.InitSchema(ctx); initErr == nil {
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

// --- Middleware 1: Request Logging ---

type responseWriterInterceptor struct {
	http.ResponseWriter
	statusCode   int
	bytesWritten int64
}

func (rw *responseWriterInterceptor) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriterInterceptor) Write(b []byte) (int, error) {
	if rw.statusCode == 0 {
		rw.statusCode = http.StatusOK
	}
	n, err := rw.ResponseWriter.Write(b)
	rw.bytesWritten += int64(n)
	return n, err
}

// RequestLoggingMiddleware logs incoming HTTP requests with latency, status, and metadata.
func (r *Router) RequestLoggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		start := time.Now()
		reqID := req.Header.Get("X-Request-ID")
		if reqID == "" {
			reqID = fmt.Sprintf("%d", start.UnixNano())
		}

		ctx := context.WithValue(req.Context(), RequestIDKey, reqID)
		req = req.WithContext(ctx)

		w.Header().Set("X-Request-ID", reqID)

		interceptor := &responseWriterInterceptor{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		next.ServeHTTP(interceptor, req)

		duration := time.Since(start)
		r.Logger.Info("http request",
			slog.String("request_id", reqID),
			slog.String("method", req.Method),
			slog.String("path", req.URL.Path),
			slog.Int("status", interceptor.statusCode),
			slog.Int64("bytes", interceptor.bytesWritten),
			slog.Duration("duration", duration),
			slog.String("remote_addr", req.RemoteAddr),
			slog.String("user_agent", req.UserAgent()),
		)
	})
}

// --- Middleware 2: CORS ---

// CORSMiddleware manages cross-origin resource sharing headers and preflight requests.
func (r *Router) CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		origin := req.Header.Get("Origin")

		allowed := false
		for _, o := range r.Config.CORSAllowedOrigins {
			if o == "*" || o == origin {
				allowed = true
				break
			}
		}

		if allowed {
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			} else {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Accept, Authorization, Content-Type, X-CSRF-Token, X-Request-ID")
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Access-Control-Max-Age", "86400")
		}

		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, req)
	})
}

// --- Middleware 3: Rate Limiting ---

type visitor struct {
	tokens     float64
	lastAccess time.Time
}

// IPForbiddenLimiter implements an in-memory token bucket rate limiter per IP address.
type IPForbiddenLimiter struct {
	mu       sync.Mutex
	visitors map[string]*visitor
	rps      float64
	burst    int
}

var (
	globalLimiter     *IPForbiddenLimiter
	globalLimiterOnce sync.Once
)

func getGlobalLimiter(rps float64, burst int) *IPForbiddenLimiter {
	globalLimiterOnce.Do(func() {
		lim := &IPForbiddenLimiter{
			visitors: make(map[string]*visitor),
			rps:      rps,
			burst:    burst,
		}
		// Periodically clean up stale IP limiters to prevent memory leak
		go func() {
			ticker := time.NewTicker(3 * time.Minute)
			for range ticker.C {
				lim.mu.Lock()
				for ip, v := range lim.visitors {
					if time.Since(v.lastAccess) > 5*time.Minute {
						delete(lim.visitors, ip)
					}
				}
				lim.mu.Unlock()
			}
		}()
		globalLimiter = lim
	})
	return globalLimiter
}

func (l *IPForbiddenLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	v, exists := l.visitors[ip]
	now := time.Now()
	if !exists {
		l.visitors[ip] = &visitor{
			tokens:     float64(l.burst) - 1,
			lastAccess: now,
		}
		return true
	}

	elapsed := now.Sub(v.lastAccess).Seconds()
	v.tokens += elapsed * l.rps
	if v.tokens > float64(l.burst) {
		v.tokens = float64(l.burst)
	}
	v.lastAccess = now

	if v.tokens >= 1.0 {
		v.tokens -= 1.0
		return true
	}

	return false
}

// RateLimiterMiddleware enforces request rate limits per client IP address.
func (r *Router) RateLimiterMiddleware(next http.Handler) http.Handler {
	limiter := getGlobalLimiter(r.Config.RateLimitRPS, r.Config.RateLimitBurst)

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		ip := req.RemoteAddr
		if xff := req.Header.Get("X-Forwarded-For"); xff != "" {
			ip = strings.TrimSpace(strings.Split(xff, ",")[0])
		}

		if !limiter.allow(ip) {
			r.Logger.Warn("rate limit exceeded", slog.String("ip", ip), slog.String("path", req.URL.Path))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "Rate limit exceeded. Please try again later.",
			})
			return
		}

		next.ServeHTTP(w, req)
	})
}

// --- Middleware 4: JWT Authentication ---

// JWTClaims defines payload fields for JWT authentication tokens.
type JWTClaims struct {
	Sub  string `json:"sub"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
	Iat  int64  `json:"iat"`
}

// OptionalJWTAuthMiddleware attempts to decode JWT claims if Bearer token is supplied, populating request context for proxy headers without enforcing authentication.
func (r *Router) OptionalJWTAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		authHeader := req.Header.Get("Authorization")
		if authHeader != "" && strings.HasPrefix(authHeader, "Bearer ") {
			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
			claims, err := r.verifyJWT(tokenStr)
			if err != nil {
				r.Logger.Warn("optional jwt auth failed with invalid/expired token", slog.String("error", err.Error()))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error": fmt.Sprintf("Unauthorized: %v", err),
				})
				return
			}
			if claims != nil {
				ctx := req.Context()
				ctx = context.WithValue(ctx, UserIDKey, claims.Sub)
				ctx = context.WithValue(ctx, UserRoleKey, claims.Role)
				ctx = context.WithValue(ctx, ClaimsKey, claims)
				req = req.WithContext(ctx)
			}
		}
		next.ServeHTTP(w, req)
	})
}

// JWTAuthMiddleware verifies HMAC-SHA256 JWT tokens in Authorization headers.
func (r *Router) JWTAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		authHeader := req.Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{
				"error": "Missing or invalid Authorization header format. Expected 'Bearer <token>'",
			})
			return
		}

		tokenStr := strings.TrimPrefix(authHeader, "Bearer ")
		claims, err := r.verifyJWT(tokenStr)
		if err != nil {
			r.Logger.Warn("jwt authentication failed", slog.String("error", err.Error()))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{
				"error": fmt.Sprintf("Unauthorized: %v", err),
			})
			return
		}

		// Inject decoded claims into request context
		ctx := req.Context()
		ctx = context.WithValue(ctx, UserIDKey, claims.Sub)
		ctx = context.WithValue(ctx, UserRoleKey, claims.Role)
		ctx = context.WithValue(ctx, ClaimsKey, claims)

		next.ServeHTTP(w, req.WithContext(ctx))
	})
}

// verifyJWT validates token signature and expiration.
func (r *Router) verifyJWT(tokenStr string) (*JWTClaims, error) {
	parts := strings.Split(tokenStr, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid token formatting")
	}

	headerB64, payloadB64, sigB64 := parts[0], parts[1], parts[2]

	mac := hmac.New(sha256.New, []byte(r.Config.JWTSecret))
	mac.Write([]byte(headerB64 + "." + payloadB64))
	expectedSig := mac.Sum(nil)

	actualSig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, fmt.Errorf("invalid signature encoding")
	}

	if !hmac.Equal(expectedSig, actualSig) {
		return nil, fmt.Errorf("invalid token signature")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("invalid payload encoding")
	}

	var claims JWTClaims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return nil, fmt.Errorf("invalid payload json")
	}

	if claims.Exp > 0 && time.Now().Unix() > claims.Exp {
		return nil, fmt.Errorf("token has expired")
	}

	return &claims, nil
}

// GenerateJWT creates a valid signed JWT for testing or login flows.
func GenerateJWT(userID, role, secret string, duration time.Duration) (string, error) {
	header := map[string]string{"alg": "HS256", "typ": "JWT"}
	headerJSON, _ := json.Marshal(header)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	now := time.Now()
	claims := JWTClaims{
		Sub:  userID,
		Role: role,
		Iat:  now.Unix(),
		Exp:  now.Add(duration).Unix(),
	}
	payloadJSON, _ := json.Marshal(claims)
	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	unsignedToken := headerB64 + "." + payloadB64

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsignedToken))
	sig := mac.Sum(nil)
	sigB64 := base64.RawURLEncoding.EncodeToString(sig)

	return unsignedToken + "." + sigB64, nil
}

// --- Handler Functions ---

// handleHealthCheck returns system health and status.
// @Summary      Health check
// @Description  Check API Gateway service health and environment
// @Tags         System
// @Produce      json
// @Success      200  {object}  map[string]interface{}
// @Router       /health [get]
func (r *Router) handleHealthCheck(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "healthy",
		"env":       r.Config.Env,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
}

// handlePing returns a simple pong response.
// @Summary      Ping gateway
// @Description  Basic ping endpoint to test server response
// @Tags         System
// @Produce      json
// @Success      200  {object}  map[string]string
// @Router       /api/v1/ping [get]
func (r *Router) handlePing(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{
		"message":   "pong",
		"timestamp": time.Now().Format(time.RFC3339),
	})
}

func checkRedisConnection() string {
	redisHost := os.Getenv("REDIS_HOST")
	if redisHost == "" {
		redisHost = "easy_redis"
	}
	redisPort := os.Getenv("REDIS_PORT")
	if redisPort == "" {
		redisPort = "6379"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(redisHost, redisPort), 500*time.Millisecond)
	if err != nil {
		conn, err = net.DialTimeout("tcp", "127.0.0.1:6380", 500*time.Millisecond)
	}
	if err != nil {
		return "disconnected"
	}
	conn.Close()
	return "connected"
}

func (r *Router) handleQueueStats(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if req.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	redisStatus := checkRedisConnection()
	delivered := atomic.LoadInt64(&r.deliveredCount)
	failed := atomic.LoadInt64(&r.failedCount)

	totalProcessed := delivered + failed
	deliveryRate := 100.0
	if totalProcessed > 0 {
		deliveryRate = math.Round((float64(delivered)/float64(totalProcessed))*1000) / 10
	}

	json.NewEncoder(w).Encode(map[string]any{
		"active_queue_len":    0,
		"scheduled_queue_len": 0,
		"dlq_len":             0,
		"delivered_today":     delivered,
		"failed_today":        failed,
		"push_delivery_rate":  deliveryRate,
		"redis_status":        redisStatus,
		"timestamp":           time.Now().Format(time.RFC3339),
	})
}
