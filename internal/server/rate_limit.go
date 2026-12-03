package server

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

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
