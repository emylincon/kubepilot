package api

import (
	"log/slog"
	"net/http"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

// NewRouter constructs the HTTP handler tree for the Kubernetes service.
func NewRouter(logger *slog.Logger, clusterID string, readiness ReadinessChecker) http.Handler {
	mux := http.NewServeMux()
	healthHandler := NewHealthHandler(logger, clusterID, readiness)

	mux.HandleFunc("GET /api/v1/health", healthHandler.Health)
	mux.HandleFunc("GET /api/v1/ready", healthHandler.Ready)

	return middleware.RequestID(middleware.Logging(logger)(mux))
}
