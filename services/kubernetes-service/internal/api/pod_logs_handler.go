package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	queryParamContainer    = "container"
	queryParamPrevious     = "previous"
	queryParamTailLines    = "tail_lines"
	queryParamSinceSeconds = "since_seconds"

	errCodeInvalidContainer        = "invalid_container"
	errCodeInvalidPrevious         = "invalid_previous"
	errCodeInvalidTailLines        = "invalid_tail_lines"
	errCodeInvalidSinceSeconds     = "invalid_since_seconds"
	errCodeContainerRequired       = "container_required"
	errCodeContainerNotFound       = "container_not_found"
	errCodeContainerNotStarted     = "container_not_started"
	errCodePreviousLogsUnavailable = "previous_logs_unavailable"
)

// PodLogsReader retrieves bounded container logs for a pod.
type PodLogsReader interface {
	GetPodLogs(ctx context.Context, namespace, name string, query models.PodLogsQuery) (models.PodLogs, error)
}

// PodLogsHandler serves container log retrieval endpoints.
type PodLogsHandler struct {
	logger  *slog.Logger
	service PodLogsReader
}

// NewPodLogsHandler constructs a PodLogsHandler with the given logger and service.
func NewPodLogsHandler(logger *slog.Logger, service PodLogsReader) *PodLogsHandler {
	return &PodLogsHandler{
		logger:  logger,
		service: service,
	}
}

// GetPodLogs handles GET /api/v1/pods/{namespace}/{name}/logs.
// Raw container log content is never written to service logs.
func (h *PodLogsHandler) GetPodLogs(w http.ResponseWriter, r *http.Request) {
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

	query, ok := parsePodLogsQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	logs, err := h.service.GetPodLogs(r.Context(), namespace, name, query)
	if err != nil {
		h.handleServiceError(w, r, namespace, name, query.Container, err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, logs)
}

func (h *PodLogsHandler) handleServiceError(
	w http.ResponseWriter,
	r *http.Request,
	namespace, name, container string,
	err error,
) {
	switch {
	case errors.Is(err, resources.ErrCacheNotSynced):
		h.logger.WarnContext(
			r.Context(),
			"kubernetes pod cache not synced",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		)
		writeError(w, r, h.logger, http.StatusServiceUnavailable, "service_unavailable", "Service is not ready to accept traffic.")
		return
	case errors.Is(err, resources.ErrPodNotFound):
		writeError(
			w,
			r,
			h.logger,
			http.StatusNotFound,
			errCodePodNotFound,
			fmt.Sprintf("Pod %s/%s was not found.", namespace, name),
		)
		return
	case errors.Is(err, resources.ErrContainerRequired):
		writeError(
			w,
			r,
			h.logger,
			http.StatusBadRequest,
			errCodeContainerRequired,
			fmt.Sprintf("Query parameter 'container' is required for pod %s/%s.", namespace, name),
		)
		return
	case errors.Is(err, resources.ErrContainerNotFound):
		writeError(
			w,
			r,
			h.logger,
			http.StatusNotFound,
			errCodeContainerNotFound,
			fmt.Sprintf("Container %q was not found in pod %s/%s.", container, namespace, name),
		)
		return
	case errors.Is(err, resources.ErrContainerNotStarted):
		msg := fmt.Sprintf("Container in pod %s/%s has not started yet.", namespace, name)
		if container != "" {
			msg = fmt.Sprintf("Container %q in pod %s/%s has not started yet.", container, namespace, name)
		}
		writeError(
			w,
			r,
			h.logger,
			http.StatusConflict,
			errCodeContainerNotStarted,
			msg,
		)
		return
	case errors.Is(err, resources.ErrPreviousLogsUnavailable):
		writeError(
			w,
			r,
			h.logger,
			http.StatusNotFound,
			errCodePreviousLogsUnavailable,
			fmt.Sprintf("Previous container logs are not available for pod %s/%s.", namespace, name),
		)
		return
	}

	writeKubernetesError(w, r, h.logger, "kubernetes get pod logs failed", err)
}

func parsePodLogsQueryOrWriteError(
	w http.ResponseWriter,
	r *http.Request,
	logger *slog.Logger,
) (models.PodLogsQuery, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidQuery, "The query string is malformed.")
		return models.PodLogsQuery{}, false
	}

	query := models.PodLogsQuery{
		TailLines: resources.DefaultLogTailLines,
	}

	if vals, present := values[queryParamContainer]; present {
		if len(vals) > 1 {
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidContainer, "Query parameter 'container' must not be specified more than once.")
			return models.PodLogsQuery{}, false
		}
		trimmed := strings.TrimSpace(vals[0])
		if trimmed == "" {
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidContainer, "Query parameter 'container' must not be blank.")
			return models.PodLogsQuery{}, false
		}
		query.Container = trimmed
	}

	if vals, present := values[queryParamPrevious]; present {
		if len(vals) > 1 {
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidPrevious, "Query parameter 'previous' must not be specified more than once.")
			return models.PodLogsQuery{}, false
		}
		switch strings.TrimSpace(vals[0]) {
		case "true":
			query.Previous = true
		case "false":
			query.Previous = false
		default:
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidPrevious, "Query parameter 'previous' must be 'true' or 'false'.")
			return models.PodLogsQuery{}, false
		}
	}

	if vals, present := values[queryParamTailLines]; present {
		if len(vals) > 1 {
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidTailLines, "Query parameter 'tail_lines' must not be specified more than once.")
			return models.PodLogsQuery{}, false
		}
		parsed, err := strconv.ParseInt(strings.TrimSpace(vals[0]), 10, 64)
		if err != nil || parsed < 1 || parsed > resources.MaxLogTailLines {
			writeError(
				w,
				r,
				logger,
				http.StatusBadRequest,
				errCodeInvalidTailLines,
				fmt.Sprintf("Query parameter 'tail_lines' must be an integer between 1 and %d.", resources.MaxLogTailLines),
			)
			return models.PodLogsQuery{}, false
		}
		query.TailLines = parsed
	}

	if vals, present := values[queryParamSinceSeconds]; present {
		if len(vals) > 1 {
			writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidSinceSeconds, "Query parameter 'since_seconds' must not be specified more than once.")
			return models.PodLogsQuery{}, false
		}
		parsed, err := strconv.ParseInt(strings.TrimSpace(vals[0]), 10, 64)
		if err != nil || parsed < 1 || parsed > resources.MaxLogSinceSeconds {
			writeError(
				w,
				r,
				logger,
				http.StatusBadRequest,
				errCodeInvalidSinceSeconds,
				fmt.Sprintf("Query parameter 'since_seconds' must be an integer between 1 and %d.", resources.MaxLogSinceSeconds),
			)
			return models.PodLogsQuery{}, false
		}
		query.SinceSeconds = &parsed
	}

	return query, true
}
