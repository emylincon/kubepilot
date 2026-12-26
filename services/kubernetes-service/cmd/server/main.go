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

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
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

	servingReadiness := api.NewAtomicReadiness(false)
	readiness := api.NewKubernetesReadiness(servingReadiness, k8sClient).WithLogger(logger)
	clusterHandler := api.NewClusterHandler(logger, cfg.ClusterID, cfg.ClusterName, k8sClient)
	server := &http.Server{
		Handler:           api.NewRouter(logger, cfg.ClusterID, readiness, clusterHandler),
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

	return serve(ctx, logger, server, listener, servingReadiness, shutdownPolicy{
		drainDelay: cfg.ShutdownDrainDelay(),
		timeout:    cfg.ShutdownTimeout(),
	})
}

func newLogger(output io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})).
		With(slog.String("service", config.ServiceName))
}
