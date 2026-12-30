package api

import (
	"log/slog"
	"net/http"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

const (
	healthPath            = "/api/v1/health"
	readyPath             = "/api/v1/ready"
	clusterPath           = "/api/v1/cluster"
	clustersPath          = "/api/v1/clusters"
	namespacesPath        = "/api/v1/namespaces"
	nodesPath             = "/api/v1/nodes"
	podsPath              = "/api/v1/pods"
	podDetailPath         = "/api/v1/pods/{namespace}/{name}"
	podLogsPath           = "/api/v1/pods/{namespace}/{name}/logs"
	deploymentsPath       = "/api/v1/deployments"
	deploymentDetailPath  = "/api/v1/deployments/{namespace}/{name}"
	deploymentHistoryPath = "/api/v1/deployments/{namespace}/{name}/history"
	servicesPath          = "/api/v1/services"
	serviceEndpointsPath  = "/api/v1/services/{namespace}/{name}/endpoints"
	workloadHealthPath    = "/api/v1/workloads/health"
	eventsPath            = "/api/v1/events"
)

// Handlers groups the optional resource HTTP handlers registered by NewRouter.
// A nil field leaves its routes unregistered.
type Handlers struct {
	Cluster        *ClusterHandler
	Namespace      *NamespaceHandler
	Node           *NodeHandler
	Pod            *PodHandler
	Deployment     *DeploymentHandler
	Service        *ServiceHandler
	WorkloadHealth *WorkloadHealthHandler
	PodLogs        *PodLogsHandler
	Event          *EventHandler
}

// NewRouter constructs the HTTP handler tree for the Kubernetes service.
// Health and readiness routes are always registered; resource routes are
// registered only for the non-nil fields of handlers.
func NewRouter(
	logger *slog.Logger,
	clusterID string,
	readiness ReadinessChecker,
	handlers Handlers,
) http.Handler {
	mux := http.NewServeMux()
	healthHandler := NewHealthHandler(logger, clusterID, readiness)

	mux.HandleFunc("GET "+healthPath, healthHandler.Health)
	mux.HandleFunc("GET "+readyPath, healthHandler.Ready)
	if handlers.Cluster != nil {
		mux.HandleFunc("GET "+clusterPath, handlers.Cluster.GetCluster)
		mux.HandleFunc("GET "+clustersPath, handlers.Cluster.ListClusters)
	}
	if handlers.Namespace != nil {
		mux.HandleFunc("GET "+namespacesPath, handlers.Namespace.ListNamespaces)
	}
	if handlers.Node != nil {
		mux.HandleFunc("GET "+nodesPath, handlers.Node.ListNodes)
	}
	if handlers.Pod != nil {
		mux.HandleFunc("GET "+podsPath, handlers.Pod.ListPods)
		mux.HandleFunc("GET "+podDetailPath, handlers.Pod.GetPod)
	}
	if handlers.Deployment != nil {
		mux.HandleFunc("GET "+deploymentsPath, handlers.Deployment.ListDeployments)
		mux.HandleFunc("GET "+deploymentDetailPath, handlers.Deployment.GetDeployment)
		mux.HandleFunc("GET "+deploymentHistoryPath, handlers.Deployment.GetDeploymentHistory)
	}
	if handlers.Service != nil {
		mux.HandleFunc("GET "+servicesPath, handlers.Service.ListServices)
		mux.HandleFunc("GET "+serviceEndpointsPath, handlers.Service.GetServiceEndpoints)
	}
	if handlers.WorkloadHealth != nil {
		mux.HandleFunc("GET "+workloadHealthPath, handlers.WorkloadHealth.GetWorkloadHealth)
	}
	if handlers.PodLogs != nil {
		mux.HandleFunc("GET "+podLogsPath, handlers.PodLogs.GetPodLogs)
	}
	if handlers.Event != nil {
		mux.HandleFunc("GET "+eventsPath, handlers.Event.ListEvents)
	}

	recovery := middleware.Recovery(logger, func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, logger, http.StatusInternalServerError, "internal_error", "An internal error occurred.")
	})
	logging := middleware.Logging(logger, healthPath, readyPath)

	return middleware.RequestID(logging(recovery(withJSONRoutingErrors(logger, mux))))
}

// withJSONRoutingErrors replaces the plain-text 404 and 405 responses of mux with the API error
// format. Responses from matched routes are not affected.
func withJSONRoutingErrors(logger *slog.Logger, mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallback, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}

		// ServeMux decides between 404 and 405 inside its fallback handler, so run that handler
		// against a probe to learn the status and the Allow header.
		probe := &routingProbe{header: make(http.Header)}
		fallback.ServeHTTP(probe, r)

		switch probe.statusCode {
		case http.StatusNotFound:
			writeError(w, r, logger, http.StatusNotFound, "not_found", "The requested resource was not found.")
		case http.StatusMethodNotAllowed:
			w.Header().Set("Allow", probe.header.Get("Allow"))
			writeError(w, r, logger, http.StatusMethodNotAllowed, "method_not_allowed", "The request method is not allowed for this resource.")
		default:
			mux.ServeHTTP(w, r)
		}
	})
}

// routingProbe is an http.ResponseWriter that keeps the status and headers and discards the body.
type routingProbe struct {
	header     http.Header
	statusCode int
}

func (p *routingProbe) Header() http.Header { return p.header }

func (p *routingProbe) WriteHeader(code int) { p.statusCode = code }

func (p *routingProbe) Write(body []byte) (int, error) { return len(body), nil }
