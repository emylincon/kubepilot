package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

func TestRequestIDPreservesIncomingHeader(t *testing.T) {
	t.Parallel()

	const expectedID = "req-12345"
	var seenInContext string

	handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenInContext = middleware.RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set(middleware.RequestIDHeader, expectedID)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if seenInContext != expectedID {
		t.Errorf("expected context request_id %q, got %q", expectedID, seenInContext)
	}
	if got := rec.Header().Get(middleware.RequestIDHeader); got != expectedID {
		t.Errorf("expected response header %q, got %q", expectedID, got)
	}
}

func TestRequestIDGeneratesWhenMissing(t *testing.T) {
	t.Parallel()

	var seenInContext string

	handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenInContext = middleware.RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if seenInContext == "" {
		t.Fatal("expected generated request_id in context, got empty string")
	}
	if got := rec.Header().Get(middleware.RequestIDHeader); got != seenInContext {
		t.Errorf("expected response header %q to match context %q", got, seenInContext)
	}
}

func TestLoggingRecordsStatusAndRequestID(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	handler := middleware.RequestID(middleware.Logging(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	req.Header.Set(middleware.RequestIDHeader, "trace-abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	logOutput := buf.String()
	if !strings.Contains(logOutput, `"request_id":"trace-abc"`) {
		t.Errorf("expected request_id in log output, got %s", logOutput)
	}
	if !strings.Contains(logOutput, `"status":201`) {
		t.Errorf("expected status 201 in log output, got %s", logOutput)
	}
}
