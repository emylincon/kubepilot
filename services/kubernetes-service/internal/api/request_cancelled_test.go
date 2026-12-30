package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
)

// statusClientClosedRequest is the non-standard status for requests the client abandoned.
// net/http does not define a constant for it.
const statusClientClosedRequest = 499

// kubernetesEndpoints lists every endpoint that reports Kubernetes errors, with a constructor for
// handlers whose service fails with err.
var kubernetesEndpoints = []struct {
	path        string
	newHandlers func(logger *slog.Logger, err error) api.Handlers
}{
	{"/api/v1/cluster", failingClusterHandlers},
	{"/api/v1/clusters", failingClusterHandlers},
	{namespacesPath, func(logger *slog.Logger, err error) api.Handlers {
		return api.Handlers{Namespace: api.NewNamespaceHandler(logger, &stubNamespaceService{err: err})}
	}},
	{nodesPath, func(logger *slog.Logger, err error) api.Handlers {
		return api.Handlers{Node: api.NewNodeHandler(logger, &stubNodeService{err: err})}
	}},
	{podsPath, failingPodHandlers},
	{podPath, failingPodHandlers},
	{podLogsPath, func(logger *slog.Logger, err error) api.Handlers {
		return api.Handlers{PodLogs: api.NewPodLogsHandler(logger, &stubPodLogsService{err: err})}
	}},
	{deploymentsPath, failingDeploymentHandlers},
	{deploymentPath, failingDeploymentHandlers},
	{deploymentHistoryPath, failingDeploymentHandlers},
	{servicesPath, failingServiceHandlers},
	{serviceEndpointsPath, failingServiceHandlers},
	{workloadHealthPath, func(logger *slog.Logger, err error) api.Handlers {
		return api.Handlers{
			WorkloadHealth: api.NewWorkloadHealthHandler(logger, &stubWorkloadHealthService{err: err}),
		}
	}},
	{eventsPath, func(logger *slog.Logger, err error) api.Handlers {
		return api.Handlers{Event: api.NewEventHandler(logger, &stubEventService{err: err})}
	}},
}

func failingClusterHandlers(logger *slog.Logger, err error) api.Handlers {
	return api.Handlers{
		Cluster: api.NewClusterHandler(logger, "kind-local", "Local Kind", &stubCluster{err: err}),
	}
}

func failingPodHandlers(logger *slog.Logger, err error) api.Handlers {
	return api.Handlers{Pod: api.NewPodHandler(logger, &stubPodService{err: err})}
}

func failingDeploymentHandlers(logger *slog.Logger, err error) api.Handlers {
	return api.Handlers{Deployment: api.NewDeploymentHandler(logger, &stubDeploymentService{err: err})}
}

func failingServiceHandlers(logger *slog.Logger, err error) api.Handlers {
	return api.Handlers{Service: api.NewServiceHandler(logger, &stubServiceService{err: err})}
}

func TestKubernetesEndpointsLogErrorsAtExpectedLevel(t *testing.T) {
	t.Parallel()

	transportError := func(cause error) error {
		return &url.Error{Op: "Get", URL: "https://10.0.0.1:6443/api?token=" + sensitiveText, Err: cause}
	}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantReason string
		wantLevel  slog.Level
	}{
		{
			"cancelled", context.Canceled,
			statusClientClosedRequest, "request_cancelled", "cancelled", slog.LevelDebug,
		},
		{
			"cancelled in transport", transportError(context.Canceled),
			statusClientClosedRequest, "request_cancelled", "cancelled", slog.LevelDebug,
		},
		{
			"wrapped cancelled in transport", fmt.Errorf("%s: %w", sensitiveText, transportError(context.Canceled)),
			statusClientClosedRequest, "request_cancelled", "cancelled", slog.LevelDebug,
		},
		{
			"deadline exceeded", context.DeadlineExceeded,
			http.StatusGatewayTimeout, "kubernetes_timeout", "timeout", slog.LevelWarn,
		},
		{
			"deadline exceeded in transport", transportError(context.DeadlineExceeded),
			http.StatusGatewayTimeout, "kubernetes_timeout", "timeout", slog.LevelWarn,
		},
		{
			"unavailable", apierrors.NewServiceUnavailable(sensitiveText),
			http.StatusServiceUnavailable, "kubernetes_unavailable", "service_unavailable", slog.LevelWarn,
		},
	}

	for _, endpoint := range kubernetesEndpoints {
		for _, tc := range tests {
			t.Run(endpoint.path+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				var logs bytes.Buffer
				logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
				// The router's access log is discarded so that only handler records are captured.
				router := api.NewRouter(
					discardLogger(), "kind-local", api.NewAtomicReadiness(true), endpoint.newHandlers(logger, tc.err),
				)
				rec := httptest.NewRecorder()

				router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, endpoint.path, nil))

				if rec.Code != tc.wantStatus {
					t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
				assertErrorLog(t, logs.String(), tc.wantLevel, tc.wantCode, tc.wantReason)
			})
		}
	}
}

// assertErrorLog checks that output is a single record with the expected level and classification,
// and that it exposes no upstream detail.
func assertErrorLog(t *testing.T, output string, wantLevel slog.Level, wantCode, wantReason string) {
	t.Helper()

	if strings.Contains(output, sensitiveText) || strings.Contains(output, "10.0.0.1") {
		t.Errorf("expected log not to expose the upstream error, got %s", output)
	}
	// Unmarshal rejects trailing data, so an additional record also fails.
	var record struct {
		Level     string `json:"level"`
		ErrorCode string `json:"error_code"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(output), &record); err != nil {
		t.Fatalf("expected exactly one JSON log record, got %q: %v", output, err)
	}
	if record.Level != wantLevel.String() {
		t.Errorf("expected log level %s, got %s", wantLevel, record.Level)
	}
	if record.ErrorCode != wantCode {
		t.Errorf("expected logged error_code %q, got %q", wantCode, record.ErrorCode)
	}
	if record.Reason != wantReason {
		t.Errorf("expected logged reason %q, got %q", wantReason, record.Reason)
	}
}

func TestReadinessCheckLogsCancellationAtDebug(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantLevel  slog.Level
		wantCode   string
		wantReason string
	}{
		{
			"cancelled", context.Canceled,
			slog.LevelDebug, "request_cancelled", "cancelled",
		},
		{
			"deadline exceeded", context.DeadlineExceeded,
			slog.LevelWarn, "kubernetes_timeout", "timeout",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			readiness := api.NewKubernetesReadiness(
				api.NewAtomicReadiness(true),
				&stubCluster{err: tc.err},
			).WithLogger(logger)

			router := api.NewRouter(discardLogger(), "kind-local", readiness, api.Handlers{})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))

			if rec.Code != http.StatusServiceUnavailable {
				t.Errorf("expected status %d, got %d", http.StatusServiceUnavailable, rec.Code)
			}
			assertSafeError(t, rec, "service_unavailable")
			assertErrorLog(t, logs.String(), tc.wantLevel, tc.wantCode, tc.wantReason)
		})
	}
}
