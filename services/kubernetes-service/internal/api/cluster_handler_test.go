package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	testKubernetesVersion = "v1.34.0"

	// sensitiveText stands in for upstream error detail that must never reach a response.
	sensitiveText = "bearer-token-abc123"
)

// stubCluster replaces the Kubernetes client. A nil err means the API is reachable.
type stubCluster struct {
	err error
}

func (s *stubCluster) ServerVersion(context.Context) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return testKubernetesVersion, nil
}

func (s *stubCluster) CheckHealth(context.Context) error { return s.err }

func newRouter(readiness api.ReadinessChecker) http.Handler {
	return newClusterRouter(readiness, &stubCluster{})
}

func newClusterRouter(readiness api.ReadinessChecker, cluster *stubCluster) http.Handler {
	clusterHandler := api.NewClusterHandler(discardLogger(), "kind-local", "Local Kind", cluster)
	namespaceHandler := api.NewNamespaceHandler(discardLogger(), &stubNamespaceService{})
	nodeHandler := api.NewNodeHandler(discardLogger(), &stubNodeService{})
	return api.NewRouter(discardLogger(), "kind-local", readiness, api.Handlers{
		Cluster:   clusterHandler,
		Namespace: namespaceHandler,
		Node:      nodeHandler,
	})
}

// assertSafeError checks the error code and that no upstream detail is exposed.
func assertSafeError(t *testing.T, rec *httptest.ResponseRecorder, wantCode string) {
	t.Helper()

	body := rec.Body.String()
	if strings.Contains(body, sensitiveText) || strings.Contains(body, "10.0.0.1") {
		t.Errorf("expected response not to expose the upstream error, got %s", body)
	}
	var resp models.ErrorResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if resp.Error.Code != wantCode {
		t.Errorf("expected error code %q, got %q", wantCode, resp.Error.Code)
	}
	if resp.Error.Message == "" {
		t.Error("expected an error message")
	}
	if got := rec.Header().Get(middleware.RequestIDHeader); resp.Error.RequestID != got {
		t.Errorf("expected request_id %q to match the response header, got %q", got, resp.Error.RequestID)
	}
}

// assertConnectedCluster checks the wire format, so it decodes into a map instead of the model.
func assertConnectedCluster(t *testing.T, cluster map[string]any) {
	t.Helper()

	want := map[string]string{
		"cluster_id":         "kind-local",
		"name":               "Local Kind",
		"kubernetes_version": testKubernetesVersion,
		"status":             "connected",
	}
	for field, value := range want {
		if cluster[field] != value {
			t.Errorf("expected %s %q, got %v", field, value, cluster[field])
		}
	}

	timestamp, _ := cluster["timestamp"].(string)
	parsed, err := time.Parse(time.RFC3339, timestamp)
	if err != nil {
		t.Fatalf("expected RFC3339 timestamp, got %q: %v", timestamp, err)
	}
	if _, offset := parsed.Zone(); offset != 0 {
		t.Errorf("expected UTC timestamp, got %q", timestamp)
	}
}

func TestClusterEndpointReturnsConnectedCluster(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	newRouter(api.NewAtomicReadiness(true)).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/cluster", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	var cluster map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&cluster); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	assertConnectedCluster(t, cluster)
}

func TestClustersEndpointListsConfiguredCluster(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	newRouter(api.NewAtomicReadiness(true)).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/clusters", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	var resp struct {
		Clusters []map[string]any `json:"clusters"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Clusters) != 1 {
		t.Fatalf("expected 1 cluster, got %d", len(resp.Clusters))
	}
	assertConnectedCluster(t, resp.Clusters[0])
}

func TestClusterEndpointsMapKubernetesErrors(t *testing.T) {
	t.Parallel()

	version := schema.GroupResource{Resource: "version"}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"unauthorized", apierrors.NewUnauthorized(sensitiveText), http.StatusUnauthorized, "kubernetes_unauthorized"},
		{"forbidden", apierrors.NewForbidden(version, "", errors.New(sensitiveText)), http.StatusForbidden, "kubernetes_forbidden"},
		{"not found", apierrors.NewNotFound(version, sensitiveText), http.StatusNotFound, "kubernetes_not_found"},
		{"timeout", fmt.Errorf("%s: %w", sensitiveText, context.DeadlineExceeded), http.StatusGatewayTimeout, "kubernetes_timeout"},
		{"unavailable", apierrors.NewServiceUnavailable(sensitiveText), http.StatusServiceUnavailable, "kubernetes_unavailable"},
		{"unexpected", errors.New(sensitiveText), http.StatusBadGateway, "kubernetes_error"},
	}

	for _, path := range []string{"/api/v1/cluster", "/api/v1/clusters"} {
		for _, tc := range tests {
			t.Run(path+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				router := newClusterRouter(api.NewAtomicReadiness(true), &stubCluster{err: tc.err})
				rec := httptest.NewRecorder()

				router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))

				if rec.Code != tc.wantStatus {
					t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
			})
		}
	}
}
