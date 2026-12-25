package middleware_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

func respondInternalError(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusInternalServerError)
}

func TestRecoveryRespondsAndLogsPanic(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	handler := middleware.RequestID(middleware.Logging(logger)(middleware.Recovery(logger, respondInternalError)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
	)))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(middleware.RequestIDHeader, "trace-abc")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", rec.Code)
	}
	for _, want := range []string{`"panic":"boom"`, `"request_id":"trace-abc"`, `"status":500`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("expected log output to contain %s, got %s", want, buf.String())
		}
	}
}

func TestRecoveryAbortsConnection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{
			name: "response already started",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "partial")
				panic("boom")
			},
		},
		{
			name:    "handler requested abort",
			handler: func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			hasResponded := false
			handler := middleware.Recovery(slog.New(slog.DiscardHandler), func(http.ResponseWriter, *http.Request) {
				hasResponded = true
			})(tc.handler)

			defer func() {
				if recovered := recover(); recovered != http.ErrAbortHandler {
					t.Errorf("expected http.ErrAbortHandler, got %v", recovered)
				}
				if hasResponded {
					t.Error("expected no error response to be written")
				}
			}()
			handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
		})
	}
}
