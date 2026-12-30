package api

import (
	"context"
	"log/slog"
	"net/http"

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
		writeKubernetesError(w, r, h.logger, "kubernetes list namespaces failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}
