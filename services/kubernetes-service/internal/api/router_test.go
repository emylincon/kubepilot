package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

type panickingReadiness struct{}

func (panickingReadiness) IsReady(context.Context) bool { panic("boom") }

func TestRouterErrorsUseAPIErrorFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   string
		wantAllow  string
	}{
		{"unknown route", http.MethodGet, "/api/v1/unknown", http.StatusNotFound, "not_found", ""},
		{"root", http.MethodGet, "/", http.StatusNotFound, "not_found", ""},
		{"disallowed method", http.MethodPost, "/api/v1/health", http.StatusMethodNotAllowed, "method_not_allowed", "GET, HEAD"},
		{"disallowed method on cluster", http.MethodPost, "/api/v1/cluster", http.StatusMethodNotAllowed, "method_not_allowed", "GET, HEAD"},
		{"disallowed method on clusters", http.MethodDelete, "/api/v1/clusters", http.StatusMethodNotAllowed, "method_not_allowed", "GET, HEAD"},
		{"disallowed method on namespaces", http.MethodPost, "/api/v1/namespaces", http.StatusMethodNotAllowed, "method_not_allowed", "GET, HEAD"},
		{"disallowed method on nodes", http.MethodDelete, "/api/v1/nodes", http.StatusMethodNotAllowed, "method_not_allowed", "GET, HEAD"},
		{"path below clusters", http.MethodGet, "/api/v1/clusters/unknown", http.StatusNotFound, "not_found", ""},
		{"handler panic", http.MethodGet, "/api/v1/ready", http.StatusInternalServerError, "internal_error", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			router := newRouter(panickingReadiness{})
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Header.Set(middleware.RequestIDHeader, "req-error")
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("expected Content-Type application/json, got %q", got)
			}
			if got := rec.Header().Get("Allow"); got != tc.wantAllow {
				t.Errorf("expected Allow %q, got %q", tc.wantAllow, got)
			}

			var resp models.ErrorResponse
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("failed to decode error response: %v", err)
			}
			if resp.Error.Code != tc.wantCode {
				t.Errorf("expected error code %q, got %q", tc.wantCode, resp.Error.Code)
			}
			if resp.Error.Message == "" {
				t.Error("expected an error message")
			}
			if resp.Error.RequestID != "req-error" {
				t.Errorf("expected request_id req-error, got %q", resp.Error.RequestID)
			}
		})
	}
}

func TestRouterServesClusterRoutes(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/api/v1/cluster", "/api/v1/clusters"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			// Cluster queries do not depend on traffic readiness, so they still work while draining.
			router := newRouter(api.NewAtomicReadiness(false))
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set(middleware.RequestIDHeader, "req-cluster")
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("expected Content-Type application/json, got %q", got)
			}
			if got := rec.Header().Get(middleware.RequestIDHeader); got != "req-cluster" {
				t.Errorf("expected X-Request-ID req-cluster, got %q", got)
			}
		})
	}
}

func TestRouterPreservesPathCleaningRedirect(t *testing.T) {
	t.Parallel()

	router := newRouter(api.NewAtomicReadiness(true))
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api//v1/health", nil))

	if got := rec.Header().Get("Location"); got != "/api/v1/health" {
		t.Errorf("expected redirect to /api/v1/health, got status %d and Location %q", rec.Code, got)
	}
}
