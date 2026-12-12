package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// ProxyHandler manages reverse proxy forwarding to upstream educational and AI microservice engines (e.g. Django DRF backend).
type ProxyHandler struct {
	targetURL   *url.URL
	proxy       *httputil.ReverseProxy
	aiProxy     *httputil.ReverseProxy
	logger      *slog.Logger
	aiLimiter   *IPForbiddenLimiter
	aiLimitMu   sync.Mutex
	aiLastSweep time.Time
}

// NewProxyHandler creates a ProxyHandler instance initialized from environment configuration.
func NewProxyHandler(logger *slog.Logger) *ProxyHandler {
	if logger == nil {
		logger = slog.Default()
	}

	backendURLStr := os.Getenv("DJANGO_BACKEND_URL")
	if backendURLStr == "" {
		backendURLStr = os.Getenv("DJANGO_SERVICE_URL")
	}

	var target *url.URL
	var revProxy *httputil.ReverseProxy

	if backendURLStr != "" {
		if u, err := url.Parse(backendURLStr); err == nil {
			target = u
			revProxy = &httputil.ReverseProxy{
				Director: func(req *http.Request) {
					req.URL.Scheme = target.Scheme
					req.URL.Host = target.Host
					req.Host = target.Host

					// 1. Strip untrusted client-supplied identity headers
					req.Header.Del("X-User-ID")
					req.Header.Del("X-User-Email")
					req.Header.Del("X-Gateway-Secret")
					req.Header.Del("X-User-Role")
					req.Header.Del("X-User-Roles")
					req.Header.Del("X-Easy-English-OAuth-Gateway")

					// 2. Propagate X-Request-ID
					reqID, _ := req.Context().Value(RequestIDKey).(string)
					if reqID == "" {
						reqID = req.Header.Get("X-Request-ID")
					}
					if reqID != "" {
						req.Header.Set("X-Request-ID", reqID)
					}

					// 3. Forward verified identity context from Go authentication middleware
					if userID, ok := req.Context().Value(UserIDKey).(string); ok && userID != "" {
						req.Header.Set("X-User-ID", userID)
						req.Header.Set("X-Gateway-Secret", os.Getenv("GATEWAY_SECRET"))
						if req.URL.Path == "/api/v1/chatgpt-practice/oauth/approve/" {
							req.Header.Set("X-Easy-English-OAuth-Gateway", os.Getenv("EASY_ENGLISH_OAUTH_GATEWAY_SECRET"))
						}
					}
					if role, ok := req.Context().Value(UserRoleKey).(string); ok && role != "" {
						req.Header.Set("X-User-Roles", role)
						req.Header.Set("X-User-Role", role)
					}
				},
				ErrorHandler: func(w http.ResponseWriter, req *http.Request, err error) {
					logger.Error("reverse proxy failure",
						slog.String("target", target.String()),
						slog.String("path", req.URL.Path),
						slog.String("error", err.Error()),
					)
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadGateway)
					_ = json.NewEncoder(w).Encode(map[string]string{
						"error":  "Upstream microservice engine unreachable",
						"detail": err.Error(),
					})
				},
			}
		}
	}

	// AI Engine upstream (port 8000)
	aiURLStr := os.Getenv("AI_ENGINE_URL")
	if aiURLStr == "" {
		aiURLStr = "http://127.0.0.1:8000"
	}
	aiTarget, _ := url.Parse(aiURLStr)
	var aiRevProxy *httputil.ReverseProxy
	if aiTarget != nil {
		aiRevProxy = httputil.NewSingleHostReverseProxy(aiTarget)
	}

	return &ProxyHandler{
		targetURL: target,
		proxy:     revProxy,
		aiProxy:   aiRevProxy,
		logger:    logger,
		aiLimiter: &IPForbiddenLimiter{visitors: make(map[string]*visitor), rps: 1.0 / 15, burst: 4},
	}
}

// RegisterRoutes registers all educational & AI reverse proxy routes onto http.ServeMux.
func (h *ProxyHandler) RegisterRoutes(mux *http.ServeMux, optionalAuth func(http.Handler) http.Handler) {
	paths := []string{
		"/api/v1/telegram-membership",
		"/api/v1/chatgpt-practice",
		"/api/v1/feedback",
		"/api/v1/sentence-builder",
		"/api/v1/content",
		"/api/v1/assessment",
		"/api/v1/vocabulary",
		"/api/v1/wordbank",
		"/api/v1/word-bank",
		"/api/v1/word_bank",
		"/api/v1/grammar",
		"/api/v1/reading",
		"/api/v1/podcast",
		"/api/v1/listening",
		"/api/v1/speaking",
		"/api/v1/writing",
		"/api/v1/placement",
		"/api/v1/mock_exam",
		"/api/v1/mock-exam",
		"/api/v1/mock-results",
		"/api/v1/curriculum",
		"/api/v1/recommendations",
		"/api/v1/content-recommendations",
		"/api/v1/learning-path",
		"/api/v1/daily-quest",
		"/api/v1/daily_quest",
		"/api/v1/motivation",
		"/api/v1/search",
		"/api/v1/analytics",
		"/api/v1/dashboard",
		"/api/v1/subscriptions",
		"/api/v1/practice",
		"/api/v1/practice-attempts",
		"/api/v1/progress",
		"/api/v1/ai",
	}

	proxyFunc := optionalAuth(http.HandlerFunc(h.ServeProxy))
	mux.Handle("GET /.well-known/oauth-authorization-server", proxyFunc)
	// Match both the exact path and its subtree without a gateway slash redirect.
	for _, path := range paths {
		mux.Handle(path+"/", proxyFunc)
		mux.Handle(path, proxyFunc)
	}
}

// ServeProxy forwards requests to the upstream Django backend or returns 503 if not configured.
func (h *ProxyHandler) ServeProxy(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimRight(r.URL.Path, "/")
	if path == "/api/v1/writing/evaluate" || path == "/api/v1/ai" || strings.HasPrefix(path, "/api/v1/ai/") {
		h.serveAI(w, r, path)
		return
	}

	if path == "/api/v1/assessment/evaluate" && r.Method == http.MethodPost {
		if !h.admitEvaluation(w, r) || !limitEvaluationBody(w, r, 128<<10) {
			return
		}
	}

	// Otherwise, forward to Django
	if h.proxy != nil && h.targetURL != nil {
		h.proxy.ServeHTTP(w, r)
		return
	}

	h.logger.Warn("upstream backend not configured for proxy request", slog.String("path", r.URL.Path))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":  "Educational/AI upstream backend service is not configured or offline",
		"status": "service_unavailable",
		"path":   r.URL.Path,
	})
}

// serveAI protects model invocations with a per-account budget and bounded request bodies.
func (h *ProxyHandler) serveAI(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Use POST for AI evaluation", http.StatusMethodNotAllowed)
		return
	}
	if h.aiProxy == nil {
		http.Error(w, "AI service is unavailable", http.StatusServiceUnavailable)
		return
	}
	if !h.admitEvaluation(w, r) {
		return
	}

	var limit int64 = 128 << 10
	switch path {
	case "/api/v1/ai/transcribe-speaking", "/api/v1/ai/evaluate-speaking":
		limit = 11 << 20 // 10 MiB file plus multipart overhead.
	}
	if !limitEvaluationBody(w, r, limit) {
		return
	}

	if path == "/api/v1/writing/evaluate" {
		path = "/api/v1/ai/evaluate-writing"
	}
	r.URL.Path, r.URL.RawPath = path, ""
	r.Header.Del("Authorization")
	r.Header.Del("X-AI-Engine-Key")
	if secret := os.Getenv("AI_ENGINE_SECRET"); secret != "" {
		r.Header.Set("X-AI-Engine-Key", secret)
	}
	h.aiProxy.ServeHTTP(w, r)
}

func (h *ProxyHandler) admitEvaluation(w http.ResponseWriter, r *http.Request) bool {
	userID, _ := r.Context().Value(UserIDKey).(string)
	if userID == "" {
		http.Error(w, "Sign in to use AI evaluation", http.StatusUnauthorized)
		return false
	}
	h.pruneAIBudget()
	if !h.aiLimiter.allow(userID) {
		w.Header().Set("Retry-After", "15")
		http.Error(w, "AI evaluation rate limit reached", http.StatusTooManyRequests)
		return false
	}
	return true
}

func limitEvaluationBody(w http.ResponseWriter, r *http.Request, limit int64) bool {
	if r.ContentLength > limit {
		http.Error(w, "AI request is too large", http.StatusRequestEntityTooLarge)
		return false
	}
	if r.Body != nil && r.Body != http.NoBody {
		reader := http.MaxBytesReader(w, r.Body, limit)
		defer reader.Close()
		body, err := io.ReadAll(reader)
		if err != nil {
			if _, tooLarge := err.(*http.MaxBytesError); tooLarge {
				http.Error(w, "AI request is too large", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "Could not read AI request", http.StatusBadRequest)
			}
			return false
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		r.TransferEncoding = nil
	}
	return true
}

func (h *ProxyHandler) pruneAIBudget() {
	h.aiLimitMu.Lock()
	defer h.aiLimitMu.Unlock()
	now := time.Now()
	if now.Sub(h.aiLastSweep) < time.Minute {
		return
	}
	h.aiLastSweep = now
	h.aiLimiter.mu.Lock()
	defer h.aiLimiter.mu.Unlock()
	for id, account := range h.aiLimiter.visitors {
		if now.Sub(account.lastAccess) > 5*time.Minute {
			delete(h.aiLimiter.visitors, id)
		}
	}
}
