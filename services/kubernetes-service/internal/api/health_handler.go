// Package api implements HTTP routing and handlers for the Kubernetes service.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// ReadinessChecker reports whether the service is ready to serve traffic.
type ReadinessChecker interface {
	IsReady(ctx context.Context) bool
}

// AtomicReadiness is a concurrency-safe ReadinessChecker backed by an atomic boolean.
type AtomicReadiness struct {
	ready atomic.Bool
}

// NewAtomicReadiness creates an AtomicReadiness initialized to initialState.
func NewAtomicReadiness(initialState bool) *AtomicReadiness {
	r := &AtomicReadiness{}
	r.ready.Store(initialState)
	return r
}

// IsReady returns the current readiness state.
func (r *AtomicReadiness) IsReady(_ context.Context) bool {
	return r.ready.Load()
}

// SetReady updates the readiness state.
func (r *AtomicReadiness) SetReady(ready bool) {
	r.ready.Store(ready)
}

// HealthHandler serves liveness and readiness endpoints.
type HealthHandler struct {
	logger    *slog.Logger
	clusterID string
	readiness ReadinessChecker
	now       func() time.Time
}

// NewHealthHandler constructs a HealthHandler with the given dependencies.
func NewHealthHandler(logger *slog.Logger, clusterID string, readiness ReadinessChecker) *HealthHandler {
	return &HealthHandler{
		logger:    logger,
		clusterID: clusterID,
		readiness: readiness,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
}

// Health reports whether the service process is alive.
func (h *HealthHandler) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, h.logger, http.StatusOK, models.HealthResponse{
		Status:    "ok",
		Service:   config.ServiceName,
		ClusterID: h.clusterID,
		Timestamp: h.now().Format(time.RFC3339),
	})
}

// Ready reports whether the service is ready to accept traffic.
func (h *HealthHandler) Ready(w http.ResponseWriter, r *http.Request) {
	if h.readiness == nil || !h.readiness.IsReady(r.Context()) {
		writeError(
			w,
			r,
			h.logger,
			http.StatusServiceUnavailable,
			"service_unavailable",
			"Service is not ready to accept traffic.",
		)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, models.ReadinessResponse{
		Status:    "ready",
		Service:   config.ServiceName,
		ClusterID: h.clusterID,
		Timestamp: h.now().Format(time.RFC3339),
	})
}

func writeJSON(w http.ResponseWriter, r *http.Request, logger *slog.Logger, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		logger.ErrorContext(
			r.Context(),
			"failed to encode JSON response",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			slog.String("error", err.Error()),
		)
	}
}

func writeError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, status int, code, message string) {
	writeJSON(w, r, logger, status, models.ErrorResponse{
		Error: models.APIError{
			Code:      code,
			Message:   message,
			RequestID: middleware.RequestIDFromContext(r.Context()),
		},
	})
}
