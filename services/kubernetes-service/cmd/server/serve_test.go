package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
)

// testTimeout only bounds a hung test; no assertion depends on it elapsing.
const testTimeout = 10 * time.Second

// signallingListener closes closed when the server stops accepting connections.
type signallingListener struct {
	net.Listener
	once   sync.Once
	closed chan struct{}
}

func (l *signallingListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return l.Listener.Close()
}

// signallingReadiness closes withdrawn when readiness is set to false.
type signallingReadiness struct {
	*api.AtomicReadiness
	once      sync.Once
	withdrawn chan struct{}
}

func (r *signallingReadiness) SetReady(ready bool) {
	r.AtomicReadiness.SetReady(ready)
	if !ready {
		r.once.Do(func() { close(r.withdrawn) })
	}
}

type runningServer struct {
	url       string
	listener  *signallingListener
	readiness *signallingReadiness
	shutdown  context.CancelFunc
	result    chan error
}

func startServer(t *testing.T, policy shutdownPolicy, handler func(api.ReadinessChecker) http.Handler) *runningServer {
	t.Helper()

	tcpListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	running := &runningServer{
		url:       "http://" + tcpListener.Addr().String(),
		listener:  &signallingListener{Listener: tcpListener, closed: make(chan struct{})},
		readiness: &signallingReadiness{AtomicReadiness: api.NewAtomicReadiness(false), withdrawn: make(chan struct{})},
		shutdown:  cancel,
		result:    make(chan error, 1),
	}
	server := &http.Server{Handler: handler(running.readiness), ReadHeaderTimeout: testTimeout}
	go func() {
		running.result <- serve(ctx, slog.New(slog.DiscardHandler), server, running.listener, running.readiness, policy)
	}()
	return running
}

func await[T any](t *testing.T, ch <-chan T, description string) T {
	t.Helper()

	select {
	case value := <-ch:
		return value
	case <-time.After(testTimeout):
		t.Fatalf("timed out waiting for %s", description)
		panic("unreachable")
	}
}

type getResult struct {
	status int
	body   string
	err    error
}

func get(url string) getResult {
	client := &http.Client{Timeout: testTimeout, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get(url)
	if err != nil {
		return getResult{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	return getResult{status: resp.StatusCode, body: string(body), err: err}
}

func getAsync(url string) <-chan getResult {
	result := make(chan getResult, 1)
	go func() { result <- get(url) }()
	return result
}

func TestServeCompletesInFlightRequestDuringShutdown(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})
	running := startServer(t, shutdownPolicy{timeout: testTimeout}, func(api.ReadinessChecker) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			close(started)
			<-release
			_, _ = io.WriteString(w, "complete")
		})
	})

	response := getAsync(running.url)
	await(t, started, "request to start")
	running.shutdown()
	await(t, running.listener.closed, "listener to close")
	close(release)

	got := await(t, response, "in-flight response")
	if got.err != nil || got.status != http.StatusOK || got.body != "complete" {
		t.Errorf("expected in-flight request to complete, got %+v", got)
	}
	if err := await(t, running.result, "serve to return"); err != nil {
		t.Errorf("expected graceful shutdown, got %v", err)
	}
}

func TestServeClosesConnectionsWhenShutdownTimesOut(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	running := startServer(t, shutdownPolicy{timeout: time.Millisecond}, func(api.ReadinessChecker) http.Handler {
		return http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			close(started)
			// Only a closed connection cancels this context and lets the handler return.
			<-r.Context().Done()
		})
	})

	response := getAsync(running.url)
	await(t, started, "request to start")
	running.shutdown()

	if err := await(t, running.result, "serve to return"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected deadline exceeded, got %v", err)
	}
	if got := await(t, response, "client error"); got.err == nil {
		t.Errorf("expected the connection to be closed, got %+v", got)
	}
}

func TestServeReportsNotReadyDuringDrainDelay(t *testing.T) {
	t.Parallel()

	drainDone := make(chan time.Time)
	policy := shutdownPolicy{
		drainDelay: time.Second,
		timeout:    testTimeout,
		waitDrain:  func(time.Duration) <-chan time.Time { return drainDone },
	}
	running := startServer(t, policy, func(readiness api.ReadinessChecker) http.Handler {
		return api.NewRouter(slog.New(slog.DiscardHandler), "test", readiness, nil, nil, nil, nil, nil, nil, nil, nil)
	})

	// Connections queue in the listener backlog, so health succeeds as soon as serving starts.
	if got := get(running.url + "/api/v1/health"); got.status != http.StatusOK {
		t.Fatalf("expected healthy server, got %+v", got)
	}
	running.shutdown()
	await(t, running.readiness.withdrawn, "readiness to be withdrawn")

	if got := get(running.url + "/api/v1/ready"); got.status != http.StatusServiceUnavailable {
		t.Errorf("expected 503 during drain delay, got %+v", got)
	}
	close(drainDone)
	if err := await(t, running.result, "serve to return"); err != nil {
		t.Errorf("expected graceful shutdown, got %v", err)
	}
}

func TestServeReturnsListenerFailure(t *testing.T) {
	t.Parallel()

	running := startServer(t, shutdownPolicy{timeout: testTimeout}, func(api.ReadinessChecker) http.Handler {
		return http.NotFoundHandler()
	})
	if err := running.listener.Close(); err != nil {
		t.Fatalf("failed to close listener: %v", err)
	}

	if err := await(t, running.result, "serve to return"); !errors.Is(err, net.ErrClosed) {
		t.Errorf("expected net.ErrClosed, got %v", err)
	}
	if running.readiness.IsReady(context.Background()) {
		t.Error("expected readiness to be withdrawn")
	}
}

func TestRunFailsWhenPortIsInUse(t *testing.T) {
	t.Parallel()

	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	t.Cleanup(func() { _ = occupied.Close() })

	kubeconfigPath := filepath.Join(t.TempDir(), "kubeconfig")
	const testKubeconfig = `apiVersion: v1
kind: Config
current-context: test
clusters:
  - name: test
    cluster:
      server: https://127.0.0.1:6443
users:
  - name: test
    user: {}
contexts:
  - name: test
    context:
      cluster: test
      user: test
`
	if err := os.WriteFile(kubeconfigPath, []byte(testKubeconfig), 0o600); err != nil {
		t.Fatalf("failed to write test kubeconfig: %v", err)
	}

	values := map[string]string{
		"K8S_SERVICE_HOST": "127.0.0.1",
		"K8S_SERVICE_PORT": strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port),
		"KUBECONFIG":       kubeconfigPath,
	}

	err = run(context.Background(), func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}, io.Discard)

	if err == nil || !strings.Contains(err.Error(), "bind HTTP listener") {
		t.Errorf("expected bind error, got %v", err)
	}
}

func TestRunFailsOnInvalidConfiguration(t *testing.T) {
	t.Parallel()

	err := run(context.Background(), func(key string) (string, bool) {
		return "invalid", key == "K8S_SERVICE_PORT"
	}, io.Discard)

	if err == nil || !strings.Contains(err.Error(), "K8S_SERVICE_PORT") {
		t.Errorf("expected configuration error, got %v", err)
	}
}
