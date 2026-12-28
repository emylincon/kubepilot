package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const workloadHealthPath = "/api/v1/workloads/health"

// stubWorkloadHealthService returns a fixed result and records the namespaces it receives.
type stubWorkloadHealthService struct {
	summary    models.WorkloadHealthSummary
	err        error
	namespaces []string
}

func (s *stubWorkloadHealthService) GetWorkloadHealth(
	_ context.Context, namespace string,
) (models.WorkloadHealthSummary, error) {
	s.namespaces = append(s.namespaces, namespace)
	return s.summary, s.err
}

func serveWorkloadHealth(service *stubWorkloadHealthService, method, target string) *httptest.ResponseRecorder {
	handler := api.NewWorkloadHealthHandler(discardLogger(), service)
	router := api.NewRouter(
		discardLogger(), "kind-local", api.NewAtomicReadiness(true), nil, nil, nil, nil, nil, nil, handler, nil,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestWorkloadHealthEndpointReturnsNamespaceSummary(t *testing.T) {
	t.Parallel()

	service := &stubWorkloadHealthService{summary: models.WorkloadHealthSummary{
		ClusterID:     "kind-local",
		Namespace:     "payments",
		OverallHealth: "unhealthy",
		Pods:          models.PodHealthCounts{Total: 10, Healthy: 4, Degraded: 3, Unhealthy: 2, Unknown: 1},
		Deployments:   models.DeploymentHealthCounts{Total: 6, Healthy: 3, Degraded: 2, Unhealthy: 1},
	}}
	rec := serveWorkloadHealth(service, http.MethodGet, workloadHealthPath+"?namespace=payments")

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"namespace": "payments",
		"overall_health": "unhealthy",
		"pods": {"total": 10, "healthy": 4, "degraded": 3, "unhealthy": 2, "unknown": 1},
		"deployments": {"total": 6, "healthy": 3, "degraded": 2, "unhealthy": 1}
	}`)
	if want := []string{"payments"}; !reflect.DeepEqual(service.namespaces, want) {
		t.Errorf("expected namespaces %q, got %q", want, service.namespaces)
	}
}

func TestWorkloadHealthEndpointIsClusterWideByDefault(t *testing.T) {
	t.Parallel()

	service := &stubWorkloadHealthService{}
	rec := serveWorkloadHealth(service, http.MethodGet, workloadHealthPath)

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
	if want := []string{""}; !reflect.DeepEqual(service.namespaces, want) {
		t.Errorf("expected namespaces %q, got %q", want, service.namespaces)
	}
}

func TestWorkloadHealthEndpointRejectsInvalidNamespace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		wantCode string
	}{
		{"invalid characters", "namespace=Not_Valid", "invalid_namespace"},
		{"dot", "namespace=payments.prod", "invalid_namespace"},
		{"too long", "namespace=" + strings.Repeat("a", 64), "invalid_namespace"},
		{"repeated", "namespace=payments&namespace=web", "invalid_namespace"},
		{"malformed query string", "namespace=%zz", "invalid_query"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubWorkloadHealthService{}
			rec := serveWorkloadHealth(service, http.MethodGet, workloadHealthPath+"?"+tc.query)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.namespaces) != 0 {
				t.Error("expected an invalid namespace not to reach the service")
			}
		})
	}
}

func TestWorkloadHealthEndpointReportsUnsyncedCache(t *testing.T) {
	t.Parallel()

	err := fmt.Errorf("get workload health: %w", resources.ErrCacheNotSynced)
	rec := serveWorkloadHealth(&stubWorkloadHealthService{err: err}, http.MethodGet, workloadHealthPath)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", rec.Code)
	}
	assertSafeError(t, rec, "service_unavailable")
}

func TestWorkloadHealthEndpointMapsUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range upstreamErrors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := fmt.Errorf("get workload health: %w", tc.err)
			rec := serveWorkloadHealth(&stubWorkloadHealthService{err: err}, http.MethodGet, workloadHealthPath)

			if rec.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
		})
	}
}

func TestWorkloadHealthEndpointRejectsOtherMethods(t *testing.T) {
	t.Parallel()

	rec := serveWorkloadHealth(&stubWorkloadHealthService{}, http.MethodPost, workloadHealthPath)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected status 405, got %d", rec.Code)
	}
	assertSafeError(t, rec, "method_not_allowed")
}
