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
	errCodeInvalidDeploymentName = "invalid_deployment_name"
	errCodeDeploymentNotFound    = "deployment_not_found"
)

// DeploymentReader retrieves normalised deployments and rollout history.
type DeploymentReader interface {
	ListDeployments(ctx context.Context, query models.ListQuery, statusFilter string) (models.ListResponse[models.Deployment], error)
	GetDeployment(ctx context.Context, namespace, name string) (models.Deployment, error)
	GetDeploymentHistory(ctx context.Context, namespace, name string) (models.DeploymentHistory, error)
}

// DeploymentHandler serves deployment discovery, detail, and rollout history endpoints.
type DeploymentHandler struct {
	logger  *slog.Logger
	service DeploymentReader
}

// NewDeploymentHandler constructs a DeploymentHandler with the given logger and service.
func NewDeploymentHandler(logger *slog.Logger, service DeploymentReader) *DeploymentHandler {
	return &DeploymentHandler{
		logger:  logger,
		service: service,
	}
}

// ListDeployments handles GET /api/v1/deployments.
func (h *DeploymentHandler) ListDeployments(w http.ResponseWriter, r *http.Request) {
	query, ok := ParseListQueryOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	statusFilter, ok := parseStatusFilterOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	resp, err := h.service.ListDeployments(r.Context(), query, statusFilter)
	if err != nil {
		h.handleServiceError(w, r, "kubernetes list deployments failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, resp)
}

// GetDeployment handles GET /api/v1/deployments/{namespace}/{name}.
func (h *DeploymentHandler) GetDeployment(w http.ResponseWriter, r *http.Request) {
	namespace, name, ok := parseDeploymentPathOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	deploy, err := h.service.GetDeployment(r.Context(), namespace, name)
	if err != nil {
		if errors.Is(err, resources.ErrDeploymentNotFound) {
			writeError(
				w,
				r,
				h.logger,
				http.StatusNotFound,
				errCodeDeploymentNotFound,
				fmt.Sprintf("Deployment %s/%s was not found.", namespace, name),
			)
			return
		}
		h.handleServiceError(w, r, "kubernetes get deployment failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, deploy)
}

// GetDeploymentHistory handles GET /api/v1/deployments/{namespace}/{name}/history.
func (h *DeploymentHandler) GetDeploymentHistory(w http.ResponseWriter, r *http.Request) {
	namespace, name, ok := parseDeploymentPathOrWriteError(w, r, h.logger)
	if !ok {
		return
	}

	history, err := h.service.GetDeploymentHistory(r.Context(), namespace, name)
	if err != nil {
		if errors.Is(err, resources.ErrDeploymentNotFound) {
			writeError(
				w,
				r,
				h.logger,
				http.StatusNotFound,
				errCodeDeploymentNotFound,
				fmt.Sprintf("Deployment %s/%s was not found.", namespace, name),
			)
			return
		}
		h.handleServiceError(w, r, "kubernetes get deployment history failed", err)
		return
	}

	writeJSON(w, r, h.logger, http.StatusOK, history)
}

func parseDeploymentPathOrWriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger) (namespace, name string, ok bool) {
	namespace = r.PathValue("namespace")
	if errs := validation.IsDNS1123Label(namespace); len(errs) > 0 {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidNamespace, "Path parameter 'namespace' must be a valid DNS-1123 label.")
		return "", "", false
	}

	name = r.PathValue("name")
	if errs := validation.IsDNS1123Subdomain(name); len(errs) > 0 {
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidDeploymentName, "Path parameter 'name' must be a valid DNS-1123 subdomain.")
		return "", "", false
	}

	return namespace, name, true
}

func (h *DeploymentHandler) handleServiceError(w http.ResponseWriter, r *http.Request, logMsg string, err error) {
	if errors.Is(err, resources.ErrCacheNotSynced) {
		h.logger.WarnContext(
			r.Context(),
			"kubernetes deployment cache not synced",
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
