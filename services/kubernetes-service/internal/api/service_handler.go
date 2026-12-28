package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	errCodeInvalidServiceName = "invalid_service_name"
	errCodeEndpointsNotFound  = "endpoints_not_found"
)

// ServiceReader retrieves normalised Kubernetes Services and their Endpoints.
type ServiceReader interface {
	ListServices(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Service], error)
	GetServiceEndpoints(ctx context.Context, namespace, name string) (models.ServiceEndpoints, error)
}

// ServiceHandler serves Kubernetes Service and Endpoints discovery endpoints.
type ServiceHandler struct {
	logger  *slog.Logger
	service ServiceReader
}

// NewServiceHandler constructs a ServiceHandler with the given logger and service.
func NewServiceHandler(logger *slog.Logger, service ServiceReader) *ServiceHandler {
	return &ServiceHandler{
		logger:  logger,
		service: service,
	}
}

// ListServices handles GET /api/v1/services.
func (h *ServiceHandler) ListServices(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListServices(r.Context(), query)
	if err != nil {
		h.handleServiceError(w, r, "kubernetes list services failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}

// GetServiceEndpoints handles GET /api/v1/services/{namespace}/{name}/endpoints.
func (h *ServiceHandler) GetServiceEndpoints(w http.ResponseWriter, r *http.Request) {
	namespace := r.PathValue("namespace")
	if errs := validation.IsDNS1123Label(namespace); len(errs) > 0 {
		writeError(w, r, h.logger, http.StatusBadRequest, errCodeInvalidNamespace, "Path parameter 'namespace' must be a valid DNS-1123 label.")
		return
	}

	name := r.PathValue("name")
	if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
		writeError(w, r, h.logger, http.StatusBadRequest, errCodeInvalidServiceName, "Path parameter 'name' must be a valid DNS-1123 subdomain.")
		return
	}

	ep, err := h.service.GetServiceEndpoints(r.Context(), namespace, name)
	if err != nil {
		if errors.Is(err, resources.ErrEndpointsNotFound) {
			writeError(
				w,
				r,
				h.logger,
				http.StatusNotFound,
				errCodeEndpointsNotFound,
				fmt.Sprintf("Endpoints for service %s/%s were not found.", namespace, name),
			)
			return
		}
		h.handleServiceError(w, r, "kubernetes get service endpoints failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, ep)
}

func (h *ServiceHandler) handleServiceError(w http.ResponseWriter, r *http.Request, logMsg string, err error) {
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
