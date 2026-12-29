// Command server runs the KubePilot Kubernetes HTTP service.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clientgo "k8s.io/client-go/kubernetes"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	// Restore default signal handling after the first signal so that a second one exits at once.
	context.AfterFunc(ctx, stop)

	if err := run(ctx, os.LookupEnv, os.Stdout); err != nil {
		newLogger(os.Stdout, slog.LevelInfo).Error(
			"kubernetes service exited with error",
			slog.String("error", err.Error()),
		)
		os.Exit(1)
	}
}

// run loads configuration, binds the listener and serves until ctx is cancelled.
func run(ctx context.Context, lookup config.LookupFunc, logOutput io.Writer) error {
	cfg, err := config.Load(lookup)
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	logger := newLogger(logOutput, cfg.LogLevel).With(slog.String("cluster_id", cfg.ClusterID))

	k8sClient, err := kubernetes.NewClientFromConfig(cfg)
	if err != nil {
		return fmt.Errorf("initialize kubernetes client: %w", err)
	}

	watcherManager, err := watchers.NewManager(k8sClient.WatchClientset(), cfg.KubernetesInformerResync(), logger)
	if err != nil {
		return fmt.Errorf("initialize kubernetes watchers: %w", err)
	}

	servingReadiness := api.NewAtomicReadiness(false)
	readiness := api.NewKubernetesReadiness(servingReadiness, k8sClient).
		WithCacheSyncer(watcherManager).
		WithLogger(logger)
	server := &http.Server{
		Handler: api.NewRouter(
			logger,
			cfg.ClusterID,
			readiness,
			buildHandlers(cfg, logger, k8sClient, watcherManager),
		),
		ReadHeaderTimeout: cfg.ReadHeaderTimeout(),
		ReadTimeout:       cfg.ReadTimeout(),
		WriteTimeout:      cfg.WriteTimeout(),
		IdleTimeout:       cfg.IdleTimeout(),
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	listener, err := net.Listen("tcp", cfg.Address())
	if err != nil {
		return fmt.Errorf("bind HTTP listener: %w", err)
	}

	watcherCtx, cancelWatchers := context.WithCancel(ctx)
	watcherManager.Start(watcherCtx)
	defer func() {
		cancelWatchers()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout())
		defer cancelShutdown()
		if err := watcherManager.Shutdown(shutdownCtx); err != nil {
			logger.Warn("informer shutdown timed out", slog.String("error", err.Error()))
		}
	}()

	return serve(ctx, logger, server, listener, servingReadiness, shutdownPolicy{
		drainDelay: cfg.ShutdownDrainDelay(),
		timeout:    cfg.ShutdownTimeout(),
	})
}

func buildHandlers(
	cfg config.Config,
	logger *slog.Logger,
	k8sClient *kubernetes.Client,
	watcherManager *watchers.Manager,
) api.Handlers {
	clusterHandler := api.NewClusterHandler(logger, cfg.ClusterID, cfg.ClusterName, k8sClient)
	namespaceService := resources.NewNamespaceService(
		k8sClient.Clientset().CoreV1().Namespaces(), cfg.ClusterID, cfg.KubernetesRequestTimeout(),
	)
	namespaceHandler := api.NewNamespaceHandler(logger, namespaceService)
	nodeService := resources.NewNodeService(watcherManager.Nodes(), watcherManager, cfg.ClusterID)
	nodeHandler := api.NewNodeHandler(logger, nodeService)
	podService := resources.NewPodService(watcherManager.Pods(), watcherManager, cfg.ClusterID)
	podHandler := api.NewPodHandler(logger, podService)
	deploymentService := resources.NewDeploymentService(
		watcherManager.Deployments(),
		replicaSetClientAdapter{clientset: k8sClient.Clientset()},
		watcherManager,
		cfg.ClusterID,
		cfg.KubernetesRequestTimeout(),
	)
	deploymentHandler := api.NewDeploymentHandler(logger, deploymentService)
	serviceService := resources.NewServiceService(
		serviceClientAdapter{clientset: k8sClient.Clientset()},
		endpointsClientAdapter{clientset: k8sClient.Clientset()},
		cfg.ClusterID,
		cfg.KubernetesRequestTimeout(),
	)
	serviceHandler := api.NewServiceHandler(logger, serviceService)
	workloadHealthService := resources.NewWorkloadHealthService(
		watcherManager.Pods(), watcherManager.Deployments(), watcherManager, cfg.ClusterID,
	)
	workloadHealthHandler := api.NewWorkloadHealthHandler(logger, workloadHealthService)
	podLogsService := resources.NewPodLogsService(
		watcherManager.Pods(),
		podLogClientAdapter{clientset: k8sClient.Clientset()},
		watcherManager,
		cfg.ClusterID,
		cfg.KubernetesRequestTimeout(),
	)
	podLogsHandler := api.NewPodLogsHandler(logger, podLogsService)
	eventService := resources.NewEventService(watcherManager.Events(), watcherManager, cfg.ClusterID)
	eventHandler := api.NewEventHandler(logger, eventService)

	return api.Handlers{
		Cluster:        clusterHandler,
		Namespace:      namespaceHandler,
		Node:           nodeHandler,
		Pod:            podHandler,
		Deployment:     deploymentHandler,
		Service:        serviceHandler,
		WorkloadHealth: workloadHealthHandler,
		PodLogs:        podLogsHandler,
		Event:          eventHandler,
	}
}

func newLogger(output io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})).
		With(slog.String("service", config.ServiceName))
}

type replicaSetClientAdapter struct {
	clientset clientgo.Interface
}

func (a replicaSetClientAdapter) List(ctx context.Context, namespace string, opts metav1.ListOptions) (*appsv1.ReplicaSetList, error) {
	return a.clientset.AppsV1().ReplicaSets(namespace).List(ctx, opts)
}

type serviceClientAdapter struct {
	clientset clientgo.Interface
}

func (a serviceClientAdapter) List(ctx context.Context, namespace string, opts metav1.ListOptions) (*corev1.ServiceList, error) {
	return a.clientset.CoreV1().Services(namespace).List(ctx, opts)
}

type endpointsClientAdapter struct {
	clientset clientgo.Interface
}

func (a endpointsClientAdapter) Get(
	ctx context.Context,
	namespace, name string,
	opts metav1.GetOptions,
) (*corev1.Endpoints, error) { //nolint:staticcheck // core/v1 Endpoints backs GET /api/v1/services/{namespace}/{name}/endpoints in Phase 1.
	return a.clientset.CoreV1().Endpoints(namespace).Get(ctx, name, opts)
}

type podLogClientAdapter struct {
	clientset clientgo.Interface
}

func (a podLogClientAdapter) GetLogs(
	ctx context.Context,
	namespace, name string,
	opts *corev1.PodLogOptions,
) (io.ReadCloser, error) {
	return a.clientset.CoreV1().Pods(namespace).GetLogs(name, opts).Stream(ctx)
}
