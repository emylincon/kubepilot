// Package api implements HTTP routing and handlers for the Kubernetes service.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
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

// KubernetesHealthChecker checks whether the Kubernetes API is reachable.
type KubernetesHealthChecker interface {
	CheckHealth(ctx context.Context) error
}

// CacheSyncer reports whether the informer caches have completed their initial sync.
type CacheSyncer interface {
	HasSynced() bool
}

// KubernetesReadiness reports ready only when the service is accepting traffic,
// any configured informer caches have synced, and the Kubernetes API is reachable.
type KubernetesReadiness struct {
	serving     ReadinessChecker
	client      KubernetesHealthChecker
	cacheSyncer CacheSyncer
	logger      *slog.Logger
}

// NewKubernetesReadiness constructs a KubernetesReadiness checker.
func NewKubernetesReadiness(serving ReadinessChecker, client KubernetesHealthChecker) *KubernetesReadiness {
	return &KubernetesReadiness{
		serving: serving,
		client:  client,
	}
}

// WithCacheSyncer requires the given informer cache syncer to report synced before ready.
func (r *KubernetesReadiness) WithCacheSyncer(syncer CacheSyncer) *KubernetesReadiness {
	r.cacheSyncer = syncer
	return r
}

// WithLogger attaches a structured logger used to record safe readiness failure reasons.
func (r *KubernetesReadiness) WithLogger(logger *slog.Logger) *KubernetesReadiness {
	r.logger = logger
	return r
}

// IsReady returns true when the service is serving traffic, Kubernetes is reachable, and caches are synced.
func (r *KubernetesReadiness) IsReady(ctx context.Context) bool {
	if r.serving == nil || !r.serving.IsReady(ctx) {
		return false
	}
	if r.client == nil {
		return false
	}
	if err := r.client.CheckHealth(ctx); err != nil {
		if r.logger != nil {
			_, code, _ := kubernetes.MapError(err)
			r.logger.LogAttrs(
				ctx,
				kubernetesErrorLevel(err),
				"kubernetes readiness check failed",
				slog.String("request_id", middleware.RequestIDFromContext(ctx)),
				slog.String("error_code", code),
				slog.String("reason", kubernetes.ErrorReason(err)),
			)
		}
		return false
	}
	if r.cacheSyncer != nil && !r.cacheSyncer.HasSynced() {
		if r.logger != nil {
			r.logger.WarnContext(
				ctx,
				"kubernetes informer caches not synced",
				slog.String("request_id", middleware.RequestIDFromContext(ctx)),
				slog.String("reason", "caches_not_synced"),
			)
		}
		return false
	}
	return true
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

func writeKubernetesError(w http.ResponseWriter, r *http.Request, logger *slog.Logger, logMsg string, err error) {
	status, code, message := kubernetes.MapError(err)
	logger.LogAttrs(
		r.Context(),
		kubernetesErrorLevel(err),
		logMsg,
		slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		slog.String("error_code", code),
		slog.String("reason", kubernetes.ErrorReason(err)),
		slog.Int("status", status),
	)
	writeError(w, r, logger, status, code, message)
}

func kubernetesErrorLevel(err error) slog.Level {
	if errors.Is(err, context.Canceled) {
		return slog.LevelDebug
	}
	return slog.LevelWarn
}
