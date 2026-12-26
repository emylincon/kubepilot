package api_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestHealthEndpointReturnsOK(t *testing.T) {
	t.Parallel()

	router := newRouter(api.NewAtomicReadiness(true))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", ct)
	}
	if rec.Header().Get(middleware.RequestIDHeader) == "" {
		t.Error("expected X-Request-ID header to be set")
	}

	var resp models.HealthResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "ok" {
		t.Errorf("expected status ok, got %q", resp.Status)
	}
	if resp.Service != config.ServiceName {
		t.Errorf("expected service %q, got %q", config.ServiceName, resp.Service)
	}
	if resp.ClusterID != "kind-local" {
		t.Errorf("expected cluster_id kind-local, got %q", resp.ClusterID)
	}
	if _, err := time.Parse(time.RFC3339, resp.Timestamp); err != nil {
		t.Errorf("expected RFC3339 timestamp, got %q: %v", resp.Timestamp, err)
	}
}

func TestReadyEndpointWhenReady(t *testing.T) {
	t.Parallel()

	readiness := api.NewAtomicReadiness(true)
	router := newRouter(readiness)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}

	var resp models.ReadinessResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Status != "ready" {
		t.Errorf("expected status ready, got %q", resp.Status)
	}
	if resp.ClusterID != "kind-local" {
		t.Errorf("expected cluster_id kind-local, got %q", resp.ClusterID)
	}
}

func TestReadyEndpointWhenNotReady(t *testing.T) {
	t.Parallel()

	readiness := api.NewAtomicReadiness(false)
	router := newRouter(readiness)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil)
	req.Header.Set(middleware.RequestIDHeader, "req-not-ready")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}

	var resp models.ErrorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if resp.Error.Code != "service_unavailable" {
		t.Errorf("expected error code service_unavailable, got %q", resp.Error.Code)
	}
	if resp.Error.RequestID != "req-not-ready" {
		t.Errorf("expected request_id req-not-ready, got %q", resp.Error.RequestID)
	}
}

func TestReadyEndpointRequiresServingAndKubernetes(t *testing.T) {
	t.Parallel()

	unreachable := errors.New("dial tcp 10.0.0.1:6443: " + sensitiveText)
	tests := []struct {
		name       string
		isServing  bool
		clusterErr error
		wantStatus int
	}{
		{"serving and reachable", true, nil, http.StatusOK},
		{"serving but unreachable", true, unreachable, http.StatusServiceUnavailable},
		{"draining but reachable", false, nil, http.StatusServiceUnavailable},
		{"draining and unreachable", false, unreachable, http.StatusServiceUnavailable},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			readiness := api.NewKubernetesReadiness(
				api.NewAtomicReadiness(tc.isServing),
				&stubCluster{err: tc.clusterErr},
			)
			rec := httptest.NewRecorder()

			newRouter(readiness).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			if tc.wantStatus == http.StatusOK {
				var resp models.ReadinessResponse
				if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
					t.Fatalf("failed to decode response: %v", err)
				}
				if resp.Status != "ready" {
					t.Errorf("expected status ready, got %q", resp.Status)
				}
				return
			}
			assertSafeError(t, rec, "service_unavailable")
		})
	}
}

func TestReadyEndpointTracksKubernetesReachability(t *testing.T) {
	t.Parallel()

	cluster := &stubCluster{err: errors.New("connection refused")}
	router := newRouter(api.NewKubernetesReadiness(api.NewAtomicReadiness(true), cluster))
	readyStatus := func() int {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))
		return rec.Code
	}

	if got := readyStatus(); got != http.StatusServiceUnavailable {
		t.Errorf("expected status 503 while unreachable, got %d", got)
	}
	cluster.err = nil
	if got := readyStatus(); got != http.StatusOK {
		t.Errorf("expected status 200 after recovery, got %d", got)
	}
}

func TestReadyEndpointWithNilChecker(t *testing.T) {
	t.Parallel()

	router := newRouter(nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}
}
