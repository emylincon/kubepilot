package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// NamespaceLister retrieves paginated normalised namespaces.
type NamespaceLister interface {
	ListNamespaces(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Namespace], error)
}

// NamespaceHandler serves namespace discovery endpoints.
type NamespaceHandler struct {
	logger  *slog.Logger
	service NamespaceLister
}

// NewNamespaceHandler constructs a NamespaceHandler with the given logger and service.
func NewNamespaceHandler(logger *slog.Logger, service NamespaceLister) *NamespaceHandler {
	return &NamespaceHandler{
		logger:  logger,
		service: service,
	}
}

// ListNamespaces handles GET /api/v1/namespaces.
func (h *NamespaceHandler) ListNamespaces(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListNamespaces(r.Context(), query)
	if err != nil {
		status, code, message := kubernetes.MapError(err)
		h.logger.WarnContext(
			r.Context(),
			"kubernetes list namespaces failed",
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
