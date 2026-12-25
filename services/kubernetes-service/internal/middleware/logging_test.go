package middleware_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

func TestLoggingRecordsRequest(t *testing.T) {
	t.Parallel()

	const probePath = "/api/v1/health"
	tests := []struct {
		name      string
		path      string
		status    int
		wantLevel string
	}{
		{"ordinary request", "/api/v1/pods", http.StatusCreated, "INFO"},
		{"successful probe", probePath, http.StatusOK, "DEBUG"},
		{"failed probe", probePath, http.StatusServiceUnavailable, "INFO"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
			handler := middleware.RequestID(middleware.Logging(logger, probePath)(
				http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(tc.status)
				}),
			))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set(middleware.RequestIDHeader, "trace-abc")

			handler.ServeHTTP(httptest.NewRecorder(), req)

			var entry struct {
				Level     string `json:"level"`
				RequestID string `json:"request_id"`
				Path      string `json:"path"`
				Status    int    `json:"status"`
			}
			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to decode log entry %q: %v", buf.String(), err)
			}
			if entry.Level != tc.wantLevel {
				t.Errorf("expected level %s, got %s", tc.wantLevel, entry.Level)
			}
			if entry.RequestID != "trace-abc" {
				t.Errorf("expected request_id trace-abc, got %q", entry.RequestID)
			}
			if entry.Path != tc.path {
				t.Errorf("expected path %q, got %q", tc.path, entry.Path)
			}
			if entry.Status != tc.status {
				t.Errorf("expected status %d, got %d", tc.status, entry.Status)
			}
		})
	}
}

func TestLoggingPreservesResponseController(t *testing.T) {
	t.Parallel()

	var flushErr error
	handler := middleware.Logging(slog.New(slog.DiscardHandler))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			flushErr = http.NewResponseController(w).Flush()
		}),
	)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if flushErr != nil {
		t.Fatalf("expected flush to reach the underlying writer, got %v", flushErr)
	}
	if !rec.Flushed {
		t.Error("expected the underlying writer to be flushed")
	}
}
