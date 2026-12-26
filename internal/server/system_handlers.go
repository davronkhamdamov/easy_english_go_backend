package server

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"easy/pkg/database"
)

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
	if os.Getenv("REDIS_URL") == "" && os.Getenv("REDIS_ADDR") == "" {
		return "disconnected"
	}
	opts, err := database.DefaultRedisConfig().Options()
	if err != nil {
		return "disconnected"
	}
	client := redis.NewClient(opts)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		return "disconnected"
	}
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
