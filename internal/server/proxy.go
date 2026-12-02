package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
)

// ProxyHandler manages reverse proxy forwarding to upstream educational and AI microservice engines (e.g. Django DRF backend).
type ProxyHandler struct {
	targetURL   *url.URL
	proxy       *httputil.ReverseProxy
	aiTargetURL *url.URL
	aiProxy     *httputil.ReverseProxy
	logger      *slog.Logger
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
					req.Header.Del("X-User-Role")
					req.Header.Del("X-User-Roles")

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

	// AI Engine upstream (port 8001)
	aiURLStr := os.Getenv("AI_ENGINE_URL")
	if aiURLStr == "" {
		aiURLStr = "http://127.0.0.1:8001"
	}
	aiTarget, _ := url.Parse(aiURLStr)
	var aiRevProxy *httputil.ReverseProxy
	if aiTarget != nil {
		aiRevProxy = httputil.NewSingleHostReverseProxy(aiTarget)
	}

	return &ProxyHandler{
		targetURL:   target,
		proxy:       revProxy,
		aiTargetURL: aiTarget,
		aiProxy:     aiRevProxy,
		logger:      logger,
	}
}

// RegisterRoutes registers all educational & AI reverse proxy routes onto http.ServeMux.
func (h *ProxyHandler) RegisterRoutes(mux *http.ServeMux, optionalAuth func(http.Handler) http.Handler) {
	routes := []string{
		"/api/v1/chatgpt-practice/",
		"/api/v1/chatgpt-practice",
		"/api/v1/content/",
		"/api/v1/content",
		"/api/v1/assessment/",
		"/api/v1/assessment",
		"/api/v1/vocabulary/",
		"/api/v1/vocabulary",
		"/api/v1/wordbank/",
		"/api/v1/wordbank",
		"/api/v1/word-bank/",
		"/api/v1/word-bank",
		"/api/v1/word_bank/",
		"/api/v1/word_bank",
		"/api/v1/grammar/",
		"/api/v1/grammar",
		"/api/v1/reading/",
		"/api/v1/reading",
		"/api/v1/listening/",
		"/api/v1/listening",
		"/api/v1/speaking/",
		"/api/v1/speaking",
		"/api/v1/writing/",
		"/api/v1/writing",
		"/api/v1/placement/",
		"/api/v1/placement",
		"/api/v1/mock_exam/",
		"/api/v1/mock_exam",
		"/api/v1/mock-exam/",
		"/api/v1/mock-exam",
		"/api/v1/mock-results/",
		"/api/v1/mock-results",
		"/api/v1/curriculum/",
		"/api/v1/curriculum",
		"/api/v1/recommendations/",
		"/api/v1/recommendations",
		"/api/v1/content-recommendations/",
		"/api/v1/content-recommendations",
		"/api/v1/learning-path/",
		"/api/v1/learning-path",
		"/api/v1/daily-quest/",
		"/api/v1/daily-quest",
		"/api/v1/daily_quest/",
		"/api/v1/daily_quest",
		"/api/v1/motivation/",
		"/api/v1/motivation",
		"/api/v1/search/",
		"/api/v1/search",
		"/api/v1/analytics/",
		"/api/v1/analytics",
		"/api/v1/dashboard/",
		"/api/v1/dashboard",
		"/api/v1/subscriptions/",
		"/api/v1/subscriptions",
		"/api/v1/practice/",
		"/api/v1/practice",
		"/api/v1/ai/",
		"/api/v1/ai",
	}

	proxyFunc := optionalAuth(http.HandlerFunc(h.ServeProxy))
	for _, route := range routes {
		mux.Handle(route, proxyFunc)
	}
}

// ServeProxy forwards requests to the upstream Django backend or returns 503 if not configured.
func (h *ProxyHandler) ServeProxy(w http.ResponseWriter, r *http.Request) {
	// If the request is for AI Engine (/api/v1/ai/...)
	if strings.HasPrefix(r.URL.Path, "/api/v1/ai") && h.aiProxy != nil {
		h.aiProxy.ServeHTTP(w, r)
		return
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
