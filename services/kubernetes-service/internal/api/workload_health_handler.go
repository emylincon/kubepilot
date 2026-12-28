package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

// WorkloadHealthReader aggregates workload health counts from informer caches.
type WorkloadHealthReader interface {
	GetWorkloadHealth(ctx context.Context, namespace string) (models.WorkloadHealthSummary, error)
}

// WorkloadHealthHandler serves the aggregate workload health summary endpoint.
type WorkloadHealthHandler struct {
	logger  *slog.Logger
	service WorkloadHealthReader
}

// NewWorkloadHealthHandler constructs a WorkloadHealthHandler with the given logger and service.
func NewWorkloadHealthHandler(logger *slog.Logger, service WorkloadHealthReader) *WorkloadHealthHandler {
	return &WorkloadHealthHandler{
		logger:  logger,
		service: service,
	}
}

// GetWorkloadHealth handles GET /api/v1/workloads/health.
func (h *WorkloadHealthHandler) GetWorkloadHealth(w http.ResponseWriter, r *http.Request) {
	namespace, ok := parseOptionalNamespaceOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	summary, err := h.service.GetWorkloadHealth(r.Context(), namespace)
	if err != nil {
		if errors.Is(err, resources.ErrCacheNotSynced) {
			h.logger.WarnContext(
				r.Context(),
				"kubernetes workload health cache not synced",
				slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			)
			writeError(w, r, h.logger, http.StatusServiceUnavailable, "service_unavailable", "Service is not ready to accept traffic.")
			return
		}

		status, code, message := kubernetes.MapError(err)
		h.logger.WarnContext(
			r.Context(),
			"kubernetes get workload health failed",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			slog.String("error_code", code),
			slog.String("reason", kubernetes.ErrorReason(err)),
			slog.Int("status", status),
		)
		writeError(w, r, h.logger, status, code, message)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, summary)
}

func parseOptionalNamespaceOrWriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger) (string, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidQuery, "The query string is malformed.")
		return "", false
	}

	vals, present := values[queryParamNamespace]
	if !present {
		return "", true
	}
	if len(vals) > 1 {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidNamespace, "Query parameter 'namespace' must not be specified more than once.")
		return "", false
	}
	ns := vals[0]
	if ns == "" {
		return "", true
	}
	if errs := validation.IsDNS1123Label(ns); len(errs) > 0 {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidNamespace, "Query parameter 'namespace' must be a valid DNS-1123 label.")
		return "", false
	}
	return ns, true
}
