package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// readinessSetter controls whether the service advertises that it can accept traffic.
type readinessSetter interface {
	SetReady(ready bool)
}

// shutdownPolicy controls the two phases of graceful shutdown.
type shutdownPolicy struct {
	// drainDelay keeps the listener open after readiness is withdrawn so that probes see a 503.
	drainDelay time.Duration
	// timeout bounds how long in-flight requests may take once the listener is closed.
	timeout time.Duration
	// waitDrain overrides time.After in tests; nil uses time.After.
	waitDrain func(time.Duration) <-chan time.Time
}

// serve handles requests on listener until ctx is cancelled, then shuts down gracefully.
// It takes ownership of listener. If in-flight requests outlast the shutdown timeout, it closes
// their connections and returns an error.
func serve(
	ctx context.Context,
	logger *slog.Logger,
	server *http.Server,
	listener net.Listener,
	readiness readinessSetter,
	policy shutdownPolicy,
) error {
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- server.Serve(listener)
	}()

	readiness.SetReady(true)
	logger.Info("HTTP server listening", slog.String("address", listener.Addr().String()))

	select {
	case err := <-serveErrCh:
		readiness.SetReady(false)
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}

	readiness.SetReady(false)
	logger.Info("shutdown requested, draining traffic", slog.Int64("drain_delay_ms", policy.drainDelay.Milliseconds()))

	waitDrain := policy.waitDrain
	if waitDrain == nil {
		waitDrain = time.After
	}

	select {
	case err := <-serveErrCh:
		return fmt.Errorf("serve HTTP: %w", err)
	case <-waitDrain(policy.drainDelay):
	}

	// ctx is already cancelled, so the shutdown deadline needs a fresh context.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), policy.timeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down HTTP server: %w", errors.Join(err, server.Close()))
	}

	logger.Info("HTTP server stopped gracefully")
	return nil
}
