package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
)

// ProxyHandler manages reverse proxy forwarding to microservice engines (e.g. Django DRF backend).
type ProxyHandler struct {
	targetURL *url.URL
	proxy     *httputil.ReverseProxy
	logger    *slog.Logger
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
			revProxy = httputil.NewSingleHostReverseProxy(target)
			revProxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
				logger.Error("reverse proxy failure", slog.String("target", target.String()), slog.String("error", err.Error()))
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadGateway)
				_ = json.NewEncoder(w).Encode(map[string]string{
					"error":  "Upstream microservice engine unreachable",
					"detail": err.Error(),
				})
			}
		}
	}

	return &ProxyHandler{
		targetURL: target,
		proxy:     revProxy,
		logger:    logger,
	}
}

// RegisterRoutes registers proxy routing patterns onto http.ServeMux.
func (h *ProxyHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/content/", h.HandleContentEngine)
	mux.HandleFunc("GET /api/v1/content/stats/", h.HandleContentEngine)
	mux.HandleFunc("GET /api/v1/content/writing-prompts/", h.HandleContentEngine)
	mux.HandleFunc("GET /api/v1/content/speaking-prompts/", h.HandleContentEngine)
	mux.HandleFunc("POST /api/v1/assessment/evaluate/", h.HandleAssessmentEngine)
	mux.HandleFunc("GET /api/v1/assessment/rubric/", h.HandleAssessmentEngine)
	mux.HandleFunc("GET /api/v1/analytics/events/", h.HandleAnalyticsEngine)
	mux.HandleFunc("GET /api/v1/analytics/daily/", h.HandleAnalyticsEngine)
	mux.HandleFunc("GET /api/v1/analytics/weekly/", h.HandleAnalyticsEngine)
	mux.HandleFunc("POST /api/v1/analytics/publish/", h.HandleAnalyticsEngine)
	mux.HandleFunc("GET /api/v1/search/", h.HandleSearchEngine)
	mux.HandleFunc("GET /api/v1/search/suggest/", h.HandleSearchEngine)
	mux.HandleFunc("GET /api/v1/content-recommendations/", h.HandleContentRecommendationEngine)
	mux.HandleFunc("GET /api/v1/content-recommendations/by-skill/", h.HandleContentRecommendationEngine)
	mux.HandleFunc("GET /api/v1/content-recommendations/next/", h.HandleContentRecommendationEngine)
}

func (h *ProxyHandler) serveProxyOrServiceUnavailable(w http.ResponseWriter, r *http.Request, engineName string) {
	if h.proxy != nil && h.targetURL != nil {
		h.proxy.ServeHTTP(w, r)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"error":  engineName + " backend service is not configured or offline",
		"status": "service_unavailable",
	})
}

func (h *ProxyHandler) HandleContentEngine(w http.ResponseWriter, r *http.Request) {
	h.serveProxyOrServiceUnavailable(w, r, "Content Engine")
}

func (h *ProxyHandler) HandleAssessmentEngine(w http.ResponseWriter, r *http.Request) {
	h.serveProxyOrServiceUnavailable(w, r, "Assessment Engine")
}

func (h *ProxyHandler) HandleAnalyticsEngine(w http.ResponseWriter, r *http.Request) {
	h.serveProxyOrServiceUnavailable(w, r, "Analytics Engine")
}

func (h *ProxyHandler) HandleSearchEngine(w http.ResponseWriter, r *http.Request) {
	h.serveProxyOrServiceUnavailable(w, r, "Search Engine")
}

func (h *ProxyHandler) HandleContentRecommendationEngine(w http.ResponseWriter, r *http.Request) {
	h.serveProxyOrServiceUnavailable(w, r, "Content Recommendation Engine")
}
