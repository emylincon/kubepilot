package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	queryParamInvolvedKind = "involved_kind"
	queryParamInvolvedName = "involved_name"
	queryParamEventType    = "type"

	errCodeInvalidInvolvedKind = "invalid_involved_kind"
	errCodeInvalidInvolvedName = "invalid_involved_name"
	errCodeInvalidEventType    = "invalid_event_type"
)

// EventReader retrieves normalised Kubernetes events from the informer cache.
type EventReader interface {
	ListEvents(ctx context.Context, query models.ListQuery, filter models.EventFilter) (models.ListResponse[models.Event], error)
}

// EventHandler serves Kubernetes event retrieval endpoints.
type EventHandler struct {
	logger  *slog.Logger
	service EventReader
}

// NewEventHandler constructs an EventHandler with the given logger and service.
func NewEventHandler(logger *slog.Logger, service EventReader) *EventHandler {
	return &EventHandler{
		logger:  logger,
		service: service,
	}
}

// ListEvents handles GET /api/v1/events.
func (h *EventHandler) ListEvents(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	filter, ok := parseEventFilterOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListEvents(r.Context(), query, filter)
	if err != nil {
		h.handleServiceError(w, r, err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}

func (h *EventHandler) handleServiceError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, resources.ErrCacheNotSynced) {
		h.logger.WarnContext(
			r.Context(),
			"kubernetes event cache not synced",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		)
		writeError(w, r, h.logger, http.StatusServiceUnavailable, "service_unavailable", "Service is not ready to accept traffic.")
		return
	}

	status, code, message := kubernetes.MapError(err)
	h.logger.WarnContext(
		r.Context(),
		"kubernetes list events failed",
		slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
		slog.String("error_code", code),
		slog.String("reason", kubernetes.ErrorReason(err)),
		slog.Int("status", status),
	)
	writeError(w, r, h.logger, status, code, message)
}

func parseEventFilterOrWriteError(
	w http.ResponseWriter,
	r *http.Request,
	logger *slog.Logger,
) (models.EventFilter, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidQuery, "The query string is malformed.")
		return models.EventFilter{}, false
	}

	involvedKind, ok := parseOptionalNonBlankParam(w, r, logger, values, queryParamInvolvedKind, errCodeInvalidInvolvedKind)
	if !ok {
		return models.EventFilter{}, false
	}

	involvedName, ok := parseOptionalNonBlankParam(w, r, logger, values, queryParamInvolvedName, errCodeInvalidInvolvedName)
	if !ok {
		return models.EventFilter{}, false
	}

	rawType, ok := parseOptionalNonBlankParam(w, r, logger, values, queryParamEventType, errCodeInvalidEventType)
	if !ok {
		return models.EventFilter{}, false
	}

	var eventType string
	if rawType != "" {
		switch {
		case strings.EqualFold(rawType, corev1.EventTypeNormal):
			eventType = corev1.EventTypeNormal
		case strings.EqualFold(rawType, corev1.EventTypeWarning):
			eventType = corev1.EventTypeWarning
		default:
			writeError(
				w,
				r,
				logger,
				http.StatusBadRequest,
				errCodeInvalidEventType,
				"Query parameter 'type' must be either 'Normal' or 'Warning'.",
			)
			return models.EventFilter{}, false
		}
	}

	return models.EventFilter{
		InvolvedKind: involvedKind,
		InvolvedName: involvedName,
		Type:         eventType,
	}, true
}

func parseOptionalNonBlankParam(
	w http.ResponseWriter,
	r *http.Request,
	logger *slog.Logger,
	values url.Values,
	key, errCode string,
) (string, bool) {
	vals, present := values[key]
	if !present {
		return "", true
	}
	if len(vals) > 1 {
		writeError(
			w,
			r,
			logger,
			http.StatusBadRequest,
			errCode,
			fmt.Sprintf("Query parameter '%s' must not be specified more than once.", key),
		)
		return "", false
	}
	trimmed := strings.TrimSpace(vals[0])
	if trimmed == "" {
		writeError(
			w,
			r,
			logger,
			http.StatusBadRequest,
			errCode,
			fmt.Sprintf("Query parameter '%s' must not be blank.", key),
		)
		return "", false
	}
	return trimmed, true
}
