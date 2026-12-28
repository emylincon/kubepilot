package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	queryParamStatus = "status"

	errCodeInvalidStatus  = "invalid_status"
	errCodeInvalidPodName = "invalid_pod_name"
	errCodePodNotFound    = "pod_not_found"
)

// PodReader retrieves normalised pods from the informer cache.
type PodReader interface {
	ListPods(ctx context.Context, query models.ListQuery, statusFilter string) (models.ListResponse[models.Pod], error)
	GetPod(ctx context.Context, namespace, name string) (models.Pod, error)
}

// PodHandler serves pod discovery and detail endpoints.
type PodHandler struct {
	logger  *slog.Logger
	service PodReader
}

// NewPodHandler constructs a PodHandler with the given logger and service.
func NewPodHandler(logger *slog.Logger, service PodReader) *PodHandler {
	return &PodHandler{
		logger:  logger,
		service: service,
	}
}

// ListPods handles GET /api/v1/pods.
func (h *PodHandler) ListPods(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	statusFilter, ok := parseStatusFilterOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListPods(r.Context(), query, statusFilter)
	if err != nil {
		h.handleServiceError(w, r, "kubernetes list pods failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}

// GetPod handles GET /api/v1/pods/{namespace}/{name}.
func (h *PodHandler) GetPod(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	if errs := validation.IsDNS1123Label(namespace); len(errs) > 0 {
		writeError(w, r, h.logger, http.StatusBadRequest, errCodeInvalidNamespace, "Path parameter 'namespace' must be a valid DNS-1123 label.")
		return
	}

	name := r.PathValue("name")
	if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
		writeError(w, r, h.logger, http.StatusBadRequest, errCodeInvalidPodName, "Path parameter 'name' must be a valid DNS-1123 subdomain.")
		return
	}

	pod, err := h.service.GetPod(r.Context(), namespace, name)
	if err != nil {
		if errors.Is(err, resources.ErrPodNotFound) {
			writeError(
				w,
				r,
				h.logger,
				http.StatusNotFound,
				errCodePodNotFound,
				fmt.Sprintf("Pod %s/%s was not found.", namespace, name),
			)
			return
		}
		h.handleServiceError(w, r, "kubernetes get pod failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, pod)
}

func (h *PodHandler) handleServiceError(w http.ResponseWriter, r *http.Request, logMsg string, err error) {
	if errors.Is(err, resources.ErrCacheNotSynced) {
		h.logger.WarnContext(
			r.Context(),
			"kubernetes pod cache not synced",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		)
		writeError(w, r, h.logger, http.StatusServiceUnavailable, "service_unavailable", "Service is not ready to accept traffic.")
		return
	}

	status, code, message := kubernetes.MapError(err)
	h.logger.WarnContext(
		r.Context(),
		logMsg,
		slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		slog.String("error_code", code),
		slog.String("reason", kubernetes.ErrorReason(err)),
		slog.Int("status", status),
	)
	writeError(w, r, h.logger, status, code, message)
}

func parseStatusFilterOrWriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger) (string, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidQuery, "The query string is malformed.")
		return "", false
	}

	vals, present := values[queryParamStatus]
	if !present {
		return "", true
	}
	if len(vals) > 1 {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidStatus, "Query parameter 'status' must not be specified more than once.")
		return "", false
	}
	trimmed := strings.TrimSpace(vals[0])
	if trimmed == "" {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidStatus, "Query parameter 'status' must not be blank.")
		return "", false
	}
	return trimmed, true
}
