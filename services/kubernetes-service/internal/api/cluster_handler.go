package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const clusterStatusConnected = "connected"

// ClusterClient retrieves cluster-level metadata from the Kubernetes API.
type ClusterClient interface {
	ServerVersion(ctx context.Context) (string, error)
}

// ClusterHandler serves cluster metadata and health endpoints.
type ClusterHandler struct {
	logger      *slog.Logger
	clusterID   string
	clusterName string
	client      ClusterClient
	now         func() time.Time
}

// NewClusterHandler constructs a ClusterHandler with the given dependencies.
func NewClusterHandler(logger *slog.Logger, clusterID, clusterName string, client ClusterClient) *ClusterHandler {
	return &ClusterHandler{
		logger:      logger,
		clusterID:   clusterID,
		clusterName: clusterName,
		client:      client,
		now: func() time.Time {
			return time.Now().UTC()
		},
	}
}

// GetCluster returns normalised metadata and connection status for the configured cluster.
func (h *ClusterHandler) GetCluster(w http.ResponseWriter, r *http.Request) {
	info, ok := h.fetchClusterInfo(w, r)
	if !ok {
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, info)
}

// ListClusters returns all configured clusters as a collection.
func (h *ClusterHandler) ListClusters(w http.ResponseWriter, r *http.Request) {
	info, ok := h.fetchClusterInfo(w, r)
	if !ok {
		return
	}
	writeJSON(w, r, h.logger, http.StatusOK, models.ClusterListResponse{
		Clusters: []models.ClusterInfo{info},
	})
}

func (h *ClusterHandler) fetchClusterInfo(w http.ResponseWriter, r *http.Request) (models.ClusterInfo, bool) {
	version, err := h.client.ServerVersion(r.Context())
	if err != nil {
		status, code, message := kubernetes.MapError(err)
		h.logger.WarnContext(
			r.Context(),
			"kubernetes cluster check failed",
			slog.String("request_id", middleware.RequestIDFromContext(r.Context())),
			slog.String("error_code", code),
			slog.String("reason", kubernetes.ErrorReason(err)),
			slog.Int("status", status),
		)
		writeError(w, r, h.logger, status, code, message)
		return models.ClusterInfo{}, false
	}

	return models.ClusterInfo{
		ClusterID:         h.clusterID,
		Name:              h.clusterName,
		KubernetesVersion: version,
		Status:            clusterStatusConnected,
		Timestamp:         h.now().Format(time.RFC3339),
	}, true
}
