package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

// NodeLister retrieves paginated normalised nodes.
type NodeLister interface {
	ListNodes(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Node], error)
}

// NodeHandler serves node discovery endpoints.
type NodeHandler struct {
	logger  *slog.Logger
	service NodeLister
}

// NewNodeHandler constructs a NodeHandler with the given logger and service.
func NewNodeHandler(logger *slog.Logger, service NodeLister) *NodeHandler {
	return &NodeHandler{
		logger:  logger,
		service: service,
	}
}

// ListNodes handles GET /api/v1/nodes.
func (h *NodeHandler) ListNodes(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListNodes(r.Context(), query)
	if err != nil {
		if errors.Is(err, resources.ErrCacheNotSynced) {
			h.logger.WarnContext(
				r.Context(),
				"kubernetes node cache not synced",
				slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			)
			writeError(w, r, h.logger, http.StatusServiceUnavailable, "service_unavailable", "Service is not ready to accept traffic.")
			return
		}

		status, code, message := kubernetes.MapError(err)
		h.logger.WarnContext(
			r.Context(),
			"kubernetes list nodes failed",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			slog.String("error_code", code),
			slog.String("reason", kubernetes.ErrorReason(err)),
			slog.Int("status", status),
		)
		writeError(w, r, h.logger, status, code, message)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}
