package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	podsPath = "/api/v1/pods"
	podPath  = podsPath + "/payments/api"

	// podJSON is the wire format of testPod.
	podJSON = `{
		"cluster_id": "kind-local",
		"name": "api",
		"namespace": "payments",
		"phase": "Running",
		"status": "CrashLoopBackOff",
		"health": "unhealthy",
		"node_name": "worker",
		"restart_count": 4,
		"containers": [{
			"name": "app",
			"image": "api:1.0",
			"ready": false,
			"restart_count": 4,
			"state": "waiting",
			"state_reason": "CrashLoopBackOff",
			"state_message": "back-off restarting failed container",
			"termination": {
				"exit_code": 1,
				"reason": "Error",
				"message": "startup failed",
				"finished_at": "2026-01-02T03:04:05Z"
			},
			"resources": {
				"requests": {"cpu": "250m", "memory": "128Mi"},
				"limits": {"cpu": "1", "memory": "256Mi"}
			}
		}],
		"init_containers": [],
		"labels": {"app": "api"},
		"created_at": "2026-01-02T03:04:05Z"
	}`
)

type podRef struct {
	namespace string
	name      string
}

// stubPodService returns fixed results and records the arguments it receives.
type stubPodService struct {
	listResp models.ListResponse[models.Pod]
	pod      models.Pod
	err      error
	queries  []models.ListQuery
	statuses []string
	refs     []podRef
}

func (s *stubPodService) ListPods(
	_ context.Context, query models.ListQuery, statusFilter string,
) (models.ListResponse[models.Pod], error) {
	s.queries = append(s.queries, query)
	s.statuses = append(s.statuses, statusFilter)
	return s.listResp, s.err
}

func (s *stubPodService) GetPod(_ context.Context, namespace, name string) (models.Pod, error) {
	s.refs = append(s.refs, podRef{namespace, name})
	return s.pod, s.err
}

func servePods(service *stubPodService, method, target string) *httptest.ResponseRecorder {
	handler := api.NewPodHandler(discardLogger(), service)
	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true), api.Handlers{Pod: handler})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func testPod() models.Pod {
	timestamp := "2026-01-02T03:04:05Z"
	return models.Pod{
		ClusterID:    "kind-local",
		Name:         "api",
		Namespace:    "payments",
		Phase:        "Running",
		Status:       "CrashLoopBackOff",
		Health:       "unhealthy",
		NodeName:     "worker",
		RestartCount: 4,
		Containers: []models.PodContainer{{
			Name:         "app",
			Image:        "api:1.0",
			RestartCount: 4,
			State:        "waiting",
			StateReason:  "CrashLoopBackOff",
			StateMessage: "back-off restarting failed container",
			Termination: &models.ContainerTermination{
				ExitCode:   1,
				Reason:     "Error",
				Message:    "startup failed",
				FinishedAt: &timestamp,
			},
			Resources: models.ContainerResources{
				Requests: models.ResourceQuantities{CPU: "250m", Memory: "128Mi"},
				Limits:   models.ResourceQuantities{CPU: "1", Memory: "256Mi"},
			},
		}},
		InitContainers: []models.PodContainer{},
		Labels:         map[string]string{"app": "api"},
		CreatedAt:      &timestamp,
	}
}

func TestPodsEndpointReturnsNormalisedPods(t *testing.T) {
	t.Parallel()

	rec := servePods(&stubPodService{listResp: models.ListResponse[models.Pod]{
		Items:      []models.Pod{testPod()},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, http.MethodGet, podsPath+"?limit=1")

	assertJSONBody(t, rec, `{
		"items": [`+podJSON+`],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestPodsEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := servePods(&stubPodService{listResp: models.ListResponse[models.Pod]{
		Items:     []models.Pod{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, http.MethodGet, podsPath)

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestPodsEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubPodService{}
	params := url.Values{
		"namespace":      {"payments"},
		"label_selector": {"app=api"},
		"status":         {"CrashLoopBackOff"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	servePods(service, http.MethodGet, podsPath+"?"+params.Encode())

	assertListQuery(t, service.queries, "app=api", 2, 4)
	if got := service.queries[0].Namespace; got != "payments" {
		t.Errorf("expected namespace payments, got %q", got)
	}
	if want := []string{"CrashLoopBackOff"}; !reflect.DeepEqual(service.statuses, want) {
		t.Errorf("expected status filters %v, got %v", want, service.statuses)
	}
}

func TestPodsEndpointAppliesNoFiltersByDefault(t *testing.T) {
	t.Parallel()

	service := &stubPodService{}
	servePods(service, http.MethodGet, podsPath)

	assertListQuery(t, service.queries, "", models.DefaultListLimit, 0)
	if got := service.queries[0].Namespace; got != "" {
		t.Errorf("expected no namespace filter, got %q", got)
	}
	if want := []string{""}; !reflect.DeepEqual(service.statuses, want) {
		t.Errorf("expected no status filter, got %q", service.statuses)
	}
}

func TestPodsEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		wantCode string
	}{
		{"invalid namespace", "namespace=Not_Valid", "invalid_namespace"},
		{"empty status", "status=", "invalid_status"},
		{"whitespace status", "status=%20%09", "invalid_status"},
		{"repeated status", "status=Running&status=Pending", "invalid_status"},
		{"repeated identical status", "status=Running&status=Running", "invalid_status"},
	}
	tests = append(tests, invalidListQueries...)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubPodService{}
			rec := servePods(service, http.MethodGet, podsPath+"?"+tc.query)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.queries) != 0 {
				t.Error("expected an invalid query not to reach the service")
			}
		})
	}
}

func TestPodEndpointReturnsNormalisedPod(t *testing.T) {
	t.Parallel()

	service := &stubPodService{pod: testPod()}
	rec := servePods(service, http.MethodGet, podPath)

	assertJSONBody(t, rec, podJSON)
	if want := []podRef{{"payments", "api"}}; !reflect.DeepEqual(service.refs, want) {
		t.Errorf("expected pod lookups %v, got %v", want, service.refs)
	}
}

func TestPodEndpointsSerialisePodReasonAndMessage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		fields string
	}{
		{"reason and message", `"reason": "Evicted", "message": "The node was low on resource: memory.",`},
		{"reason only", `"reason": "DeadlineExceeded",`},
		{"message only", `"message": "The node was low on resource: memory.",`},
		{"ordinary pod omits both", ""},
	}

	for _, tc := range tests {
		wantPod := strings.Replace(podJSON, "{", "{"+tc.fields, 1)

		// Decoding the wire format checks the JSON names in both directions.
		var pod models.Pod
		if err := json.Unmarshal([]byte(wantPod), &pod); err != nil {
			t.Fatalf("failed to decode pod: %v", err)
		}

		t.Run("list/"+tc.name, func(t *testing.T) {
			t.Parallel()

			rec := servePods(&stubPodService{listResp: models.ListResponse[models.Pod]{
				Items:     []models.Pod{pod},
				Limit:     50,
				ClusterID: "kind-local",
			}}, http.MethodGet, podsPath)

			assertJSONBody(t, rec, `{"items": [`+wantPod+`], "limit": 50, "cluster_id": "kind-local"}`)
		})
		t.Run("detail/"+tc.name, func(t *testing.T) {
			t.Parallel()

			rec := servePods(&stubPodService{pod: pod}, http.MethodGet, podPath)

			assertJSONBody(t, rec, wantPod)
		})
	}
}

func TestPodEndpointAcceptsSubdomainName(t *testing.T) {
	t.Parallel()

	// Pod names are DNS-1123 subdomains, so they may contain dots and exceed 63 characters.
	name := "api.v1." + strings.Repeat("a", 63)
	service := &stubPodService{pod: testPod()}
	rec := servePods(service, http.MethodGet, podsPath+"/payments/"+name)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
	if want := []podRef{{"payments", name}}; !reflect.DeepEqual(service.refs, want) {
		t.Errorf("expected pod lookups %v, got %v", want, service.refs)
	}
}

func TestPodEndpointRejectsInvalidPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		path     string
		wantCode string
	}{
		{"uppercase namespace", "/Payments/api", "invalid_namespace"},
		{"namespace with dot", "/payments.prod/api", "invalid_namespace"},
		{"namespace too long", "/" + strings.Repeat("a", 64) + "/api", "invalid_namespace"},
		{"uppercase name", "/payments/API", "invalid_pod_name"},
		{"name with underscore", "/payments/api_1", "invalid_pod_name"},
		{"name with encoded space", "/payments/api%201", "invalid_pod_name"},
		{"name with encoded slash", "/payments/api%2F1", "invalid_pod_name"},
		{"name too long", "/payments/" + strings.Repeat("a", 254), "invalid_pod_name"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubPodService{}
			rec := servePods(service, http.MethodGet, podsPath+tc.path)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.refs) != 0 {
				t.Error("expected an invalid path not to reach the service")
			}
		})
	}
}

func TestPodEndpointReportsMissingPod(t *testing.T) {
	t.Parallel()

	// Wrapping the sentinel checks that the handler matches it with errors.Is.
	err := fmt.Errorf("get pod %s: %w", sensitiveText, resources.ErrPodNotFound)
	rec := servePods(&stubPodService{err: err}, http.MethodGet, podPath)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}
	assertSafeError(t, rec, "pod_not_found")

	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if want := "Pod payments/api was not found."; resp.Error.Message != want {
		t.Errorf("expected message %q, got %q", want, resp.Error.Message)
	}
}

func TestPodEndpointsReportUnsyncedCache(t *testing.T) {
	t.Parallel()

	for _, path := range []string{podsPath, podPath} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			err := fmt.Errorf("read pods: %w", resources.ErrCacheNotSynced)
			rec := servePods(&stubPodService{err: err}, http.MethodGet, path)

			if rec.Code != http.StatusServiceUnavailable {
				t.Errorf("expected status 503, got %d", rec.Code)
			}
			assertSafeError(t, rec, "service_unavailable")
		})
	}
}

func TestPodEndpointsMapUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, path := range []string{podsPath, podPath} {
		for _, tc := range upstreamErrors {
			t.Run(path+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				err := fmt.Errorf("read pods: %w", tc.err)
				rec := servePods(&stubPodService{err: err}, http.MethodGet, path)

				if rec.Code != tc.wantStatus {
					t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
			})
		}
	}
}

func TestPodEndpointsRejectOtherMethods(t *testing.T) {
	t.Parallel()

	for _, path := range []string{podsPath, podPath} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := servePods(&stubPodService{}, http.MethodDelete, path)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("expected status 405, got %d", rec.Code)
			}
			assertSafeError(t, rec, "method_not_allowed")
		})
	}
}
