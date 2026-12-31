package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const podLogsPath = podPath + "/logs"

type podLogsCall struct {
	namespace string
	name      string
	query     models.PodLogsQuery
}

// stubPodLogsService returns fixed results and records the arguments it receives.
type stubPodLogsService struct {
	logs  models.PodLogs
	err   error
	calls []podLogsCall
}

func (s *stubPodLogsService) GetPodLogs(
	_ context.Context, namespace, name string, query models.PodLogsQuery,
) (models.PodLogs, error) {
	s.calls = append(s.calls, podLogsCall{namespace, name, query})
	return s.logs, s.err
}

func servePodLogs(service *stubPodLogsService, method, target string) *httptest.ResponseRecorder {
	return servePodLogsWithLogger(discardLogger(), service, method, target)
}

func servePodLogsWithLogger(
	logger *slog.Logger, service *stubPodLogsService, method, target string,
) *httptest.ResponseRecorder {
	handler := api.NewPodLogsHandler(logger, service)
	router := api.NewRouter(
		logger, "kind-local", api.NewAtomicReadiness(true), api.Handlers{PodLogs: handler},
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestPodLogsEndpointReturnsLogs(t *testing.T) {
	t.Parallel()

	rec := servePodLogs(&stubPodLogsService{logs: models.PodLogs{
		ClusterID:     "kind-local",
		Namespace:     "payments",
		Pod:           "api",
		Container:     "app",
		Previous:      true,
		Logs:          "starting\n<ready>\n",
		Truncated:     true,
		BytesReturned: 17,
	}}, http.MethodGet, podLogsPath+"?previous=true")

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"namespace": "payments",
		"pod": "api",
		"container": "app",
		"previous": true,
		"logs": "starting\n<ready>\n",
		"truncated": true,
		"bytes_returned": 17
	}`)
}

func TestPodLogsEndpointReturnsEmptyLogs(t *testing.T) {
	t.Parallel()

	rec := servePodLogs(&stubPodLogsService{logs: models.PodLogs{
		ClusterID: "kind-local",
		Namespace: "payments",
		Pod:       "api",
		Container: "app",
	}}, http.MethodGet, podLogsPath)

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"namespace": "payments",
		"pod": "api",
		"container": "app",
		"previous": false,
		"logs": "",
		"truncated": false,
		"bytes_returned": 0
	}`)
}

func TestPodLogsEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	sinceSeconds := func(seconds int64) *int64 { return &seconds }
	tests := []struct {
		name  string
		query string
		want  models.PodLogsQuery
	}{
		{"defaults", "", models.PodLogsQuery{TailLines: 200}},
		{
			"every parameter",
			"?container=app&previous=true&tail_lines=50&since_seconds=60",
			models.PodLogsQuery{Container: "app", Previous: true, TailLines: 50, SinceSeconds: sinceSeconds(60)},
		},
		{"previous false", "?previous=false", models.PodLogsQuery{TailLines: 200}},
		{"minimum tail lines", "?tail_lines=1", models.PodLogsQuery{TailLines: 1}},
		{"maximum tail lines", "?tail_lines=1000", models.PodLogsQuery{TailLines: 1000}},
		{"minimum since seconds", "?since_seconds=1", models.PodLogsQuery{TailLines: 200, SinceSeconds: sinceSeconds(1)}},
		{"maximum since seconds", fmt.Sprintf("?since_seconds=%d", resources.MaxLogSinceSeconds), models.PodLogsQuery{TailLines: 200, SinceSeconds: sinceSeconds(resources.MaxLogSinceSeconds)}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubPodLogsService{}
			rec := servePodLogs(service, http.MethodGet, podLogsPath+tc.query)

			if rec.Code != http.StatusOK {
				t.Errorf("expected status 200, got %d", rec.Code)
			}
			want := []podLogsCall{{"payments", "api", tc.want}}
			if !reflect.DeepEqual(service.calls, want) {
				t.Errorf("expected service calls %+v, got %+v", want, service.calls)
			}
		})
	}
}

func TestPodLogsEndpointAcceptsSubdomainName(t *testing.T) {
	t.Parallel()

	// Pod names are DNS-1123 subdomains, so they may contain dots and exceed 63 characters.
	name := "api.v1." + strings.Repeat("a", 63)
	service := &stubPodLogsService{}
	rec := servePodLogs(service, http.MethodGet, podsPath+"/payments/"+name+"/logs")

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
	if len(service.calls) != 1 || service.calls[0].name != name {
		t.Errorf("expected one request for pod %q, got %+v", name, service.calls)
	}
}

func TestPodLogsEndpointRejectsInvalidRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		target   string
		wantCode string
	}{
		{"uppercase namespace", podsPath + "/Payments/api/logs", "invalid_namespace"},
		{"namespace with dot", podsPath + "/payments.prod/api/logs", "invalid_namespace"},
		{"namespace too long", podsPath + "/" + strings.Repeat("a", 64) + "/api/logs", "invalid_namespace"},
		{"uppercase name", podsPath + "/payments/API/logs", "invalid_pod_name"},
		{"name with underscore", podsPath + "/payments/api_1/logs", "invalid_pod_name"},
		{"name with encoded slash", podsPath + "/payments/api%2F1/logs", "invalid_pod_name"},
		{"name too long", podsPath + "/payments/" + strings.Repeat("a", 254) + "/logs", "invalid_pod_name"},

		{"malformed query", podLogsPath + "?container=%zz", "invalid_query"},

		{"empty container", podLogsPath + "?container=", "invalid_container"},
		{"whitespace container", podLogsPath + "?container=%20%09", "invalid_container"},
		{"repeated container", podLogsPath + "?container=app&container=proxy", "invalid_container"},

		{"empty previous", podLogsPath + "?previous=", "invalid_previous"},
		{"numeric previous", podLogsPath + "?previous=1", "invalid_previous"},
		{"uppercase previous", podLogsPath + "?previous=TRUE", "invalid_previous"},
		{"repeated previous", podLogsPath + "?previous=true&previous=true", "invalid_previous"},

		{"empty tail lines", podLogsPath + "?tail_lines=", "invalid_tail_lines"},
		{"zero tail lines", podLogsPath + "?tail_lines=0", "invalid_tail_lines"},
		{"negative tail lines", podLogsPath + "?tail_lines=-1", "invalid_tail_lines"},
		{"tail lines above maximum", podLogsPath + "?tail_lines=1001", "invalid_tail_lines"},
		{"fractional tail lines", podLogsPath + "?tail_lines=1.5", "invalid_tail_lines"},
		{"non-numeric tail lines", podLogsPath + "?tail_lines=all", "invalid_tail_lines"},
		{"repeated tail lines", podLogsPath + "?tail_lines=10&tail_lines=10", "invalid_tail_lines"},

		{"empty since seconds", podLogsPath + "?since_seconds=", "invalid_since_seconds"},
		{"zero since seconds", podLogsPath + "?since_seconds=0", "invalid_since_seconds"},
		{"negative since seconds", podLogsPath + "?since_seconds=-1", "invalid_since_seconds"},
		{"non-numeric since seconds", podLogsPath + "?since_seconds=1h", "invalid_since_seconds"},
		{"overflowing since seconds", podLogsPath + "?since_seconds=9223372036854775808", "invalid_since_seconds"},
		{"since seconds above max", fmt.Sprintf("%s?since_seconds=%d", podLogsPath, resources.MaxLogSinceSeconds+1), "invalid_since_seconds"},
		{"repeated since seconds", podLogsPath + "?since_seconds=60&since_seconds=60", "invalid_since_seconds"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubPodLogsService{}
			rec := servePodLogs(service, http.MethodGet, tc.target)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.calls) != 0 {
				t.Error("expected an invalid request not to reach the service")
			}
		})
	}
}

func TestPodLogsEndpointMapsServiceErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"unsynced cache", resources.ErrCacheNotSynced, http.StatusServiceUnavailable, "service_unavailable"},
		{"missing pod", resources.ErrPodNotFound, http.StatusNotFound, "pod_not_found"},
		{"ambiguous container", resources.ErrContainerRequired, http.StatusBadRequest, "container_required"},
		{"missing container", resources.ErrContainerNotFound, http.StatusNotFound, "container_not_found"},
		{
			"unavailable previous logs",
			resources.ErrPreviousLogsUnavailable, http.StatusNotFound, "previous_logs_unavailable",
		},
		{"container not started", resources.ErrContainerNotStarted, http.StatusConflict, "container_not_started"},
		{"bad request", apierrors.NewBadRequest(sensitiveText), http.StatusBadGateway, "kubernetes_error"},
		{
			"node not found", apierrors.NewNotFound(schema.GroupResource{Resource: "nodes"}, "node-1"),
			http.StatusNotFound, "kubernetes_not_found",
		},
	}
	tests = append(tests, upstreamErrors...)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// Wrapping the error checks that the handler matches it with errors.Is.
			err := fmt.Errorf("get pod logs %s: %w", sensitiveText, tc.err)
			rec := servePodLogs(&stubPodLogsService{err: err}, http.MethodGet, podLogsPath+"?container=app")

			if rec.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
		})
	}
}

func TestPodLogsEndpointNamesMissingPod(t *testing.T) {
	t.Parallel()

	rec := servePodLogs(&stubPodLogsService{err: resources.ErrPodNotFound}, http.MethodGet, podLogsPath)

	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if want := "Pod payments/api was not found."; resp.Error.Message != want {
		t.Errorf("expected message %q, got %q", want, resp.Error.Message)
	}
}

func TestPodLogsEndpointHidesKubernetesDetailWhenContainerNotStarted(t *testing.T) {
	t.Parallel()

	const upstreamDetail = "trying and failing to pull image"
	err := fmt.Errorf("%w: %w", resources.ErrContainerNotStarted, apierrors.NewBadRequest(
		`container "app" in pod "api" is waiting to start: `+upstreamDetail,
	))

	// The container parameter is optional for a pod with one container.
	for _, query := range []string{"", "?container=app"} {
		rec := servePodLogs(&stubPodLogsService{err: err}, http.MethodGet, podLogsPath+query)

		if rec.Code != http.StatusConflict {
			t.Errorf("expected status 409 for query %q, got %d", query, rec.Code)
		}
		assertSafeError(t, rec, "container_not_started")

		if body := rec.Body.String(); strings.Contains(body, upstreamDetail) {
			t.Errorf("expected response not to expose the Kubernetes message, got %s", body)
		}
	}
}

func TestPodLogsEndpointDoesNotLogContainerOutput(t *testing.T) {
	t.Parallel()

	const payload = "card=4111111111111111"
	tests := []struct {
		name    string
		service *stubPodLogsService
	}{
		{"success", &stubPodLogsService{logs: models.PodLogs{Logs: payload, BytesReturned: len(payload)}}},
		{"failure", &stubPodLogsService{
			logs: models.PodLogs{Logs: payload},
			err:  errors.New("read log stream after " + payload),
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var output bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
			servePodLogsWithLogger(logger, tc.service, http.MethodGet, podLogsPath)

			if len(tc.service.calls) != 1 {
				t.Fatalf("expected 1 service call, got %d", len(tc.service.calls))
			}
			if output.Len() == 0 {
				t.Error("expected the request to be logged")
			}
			if strings.Contains(output.String(), payload) {
				t.Errorf("expected container output not to be logged, got %s", output.String())
			}
		})
	}
}

func TestPodLogsEndpointRejectsOtherMethods(t *testing.T) {
	t.Parallel()

	service := &stubPodLogsService{}
	rec := servePodLogs(service, http.MethodPost, podLogsPath)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected status 405, got %d", rec.Code)
	}
	assertSafeError(t, rec, "method_not_allowed")
	if len(service.calls) != 0 {
		t.Error("expected a rejected method not to reach the service")
	}
}
