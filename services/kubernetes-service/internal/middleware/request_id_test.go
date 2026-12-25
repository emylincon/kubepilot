package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
)

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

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

	if !uuidV4.MatchString(seenInContext) {
		t.Fatalf("expected generated request_id to be a UUIDv4, got %q", seenInContext)
	}
	if got := rec.Header().Get(middleware.RequestIDHeader); got != seenInContext {
		t.Errorf("expected response header %q to match context %q", got, seenInContext)
	}
}

func TestRequestIDValidatesIncomingHeader(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		incoming     string
		wantReplaced bool
	}{
		{"maximum length", strings.Repeat("a", 128), false},
		{"all permitted punctuation", "a.b_c-1", false},
		{"too long", strings.Repeat("a", 129), true},
		{"contains space", "abc def", true},
		{"contains newline", "abc\ndef", true},
		{"trailing newline", "abc\n", true},
		{"contains quote", `abc"def`, true},
		{"non-ASCII", "réq", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			handler := middleware.RequestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(middleware.RequestIDHeader, tc.incoming)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			got := rec.Header().Get(middleware.RequestIDHeader)
			if tc.wantReplaced && !uuidV4.MatchString(got) {
				t.Errorf("expected invalid ID to be replaced with a UUIDv4, got %q", got)
			}
			if !tc.wantReplaced && got != tc.incoming {
				t.Errorf("expected ID %q to be preserved, got %q", tc.incoming, got)
			}
		})
	}
}
