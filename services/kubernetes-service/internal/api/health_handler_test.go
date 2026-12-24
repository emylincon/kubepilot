package api_test

import (
	"encoding/json"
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

	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true))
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
	router := api.NewRouter(discardLogger(), "kind-local", readiness)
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
	router := api.NewRouter(discardLogger(), "kind-local", readiness)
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

func TestReadyEndpointWithNilChecker(t *testing.T) {
	t.Parallel()

	router := api.NewRouter(discardLogger(), "kind-local", nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status 503, got %d", rec.Code)
	}
}

func TestHealthEndpointRejectsNonGetMethod(t *testing.T) {
	t.Parallel()

	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/health", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected status 405, got %d", rec.Code)
	}
}
