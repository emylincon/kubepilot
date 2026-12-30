package kubernetes_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
)

// statusClientClosedRequest is the non-standard status for requests the client abandoned.
// net/http does not define a constant for it.
const statusClientClosedRequest = 499

func TestErrorReason(t *testing.T) {
	t.Parallel()

	transportError := func(cause error) error {
		return &url.Error{Op: "Get", URL: "https://10.0.0.1:6443/version", Err: cause}
	}

	tests := []struct {
		name string
		err  error
		want string
	}{
		{"cancelled", context.Canceled, "cancelled"},
		{"cancelled in transport", transportError(context.Canceled), "cancelled"},
		{
			"cancelled while dialling",
			transportError(&net.OpError{Op: "dial", Net: "tcp", Err: context.Canceled}),
			"cancelled",
		},
		{"deadline exceeded", context.DeadlineExceeded, "timeout"},
		{"deadline exceeded in transport", transportError(context.DeadlineExceeded), "timeout"},
		{"service unavailable", apierrors.NewServiceUnavailable("overloaded"), "service_unavailable"},
		{
			"connection refused",
			transportError(&net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}),
			"network",
		},
		{"other transport failure", transportError(errors.New("malformed response")), "transport"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := kubernetes.ErrorReason(tc.err); got != tc.want {
				t.Errorf("expected reason %q, got %q", tc.want, got)
			}
			wrapped := fmt.Errorf("get server version: %w", tc.err)
			if got := kubernetes.ErrorReason(wrapped); got != tc.want {
				t.Errorf("expected wrapped error reason %q, got %q", tc.want, got)
			}
		})
	}
}

func TestMapError(t *testing.T) {
	t.Parallel()

	const (
		secret = "bearer-token-abc123"
		apiURL = "https://10.0.0.1:6443/version"
	)
	pods := schema.GroupResource{Resource: "pods"}
	transportError := func(cause error) error {
		return &url.Error{Op: "Get", URL: apiURL + "?token=" + secret, Err: cause}
	}
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}

	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"unauthorized", apierrors.NewUnauthorized(secret), http.StatusUnauthorized, "kubernetes_unauthorized"},
		{"forbidden", apierrors.NewForbidden(pods, secret, errors.New(secret)), http.StatusForbidden, "kubernetes_forbidden"},
		{"not found", apierrors.NewNotFound(pods, secret), http.StatusNotFound, "kubernetes_not_found"},
		{"cancelled", context.Canceled, statusClientClosedRequest, "request_cancelled"},
		{"cancelled in transport", transportError(context.Canceled), statusClientClosedRequest, "request_cancelled"},
		{
			"cancelled while dialling",
			transportError(&net.OpError{Op: "dial", Net: "tcp", Err: context.Canceled}),
			statusClientClosedRequest, "request_cancelled",
		},
		{"deadline exceeded", context.DeadlineExceeded, http.StatusGatewayTimeout, "kubernetes_timeout"},
		{"deadline exceeded in transport", transportError(context.DeadlineExceeded), http.StatusGatewayTimeout, "kubernetes_timeout"},
		{"API timeout", apierrors.NewTimeoutError(secret, 1), http.StatusGatewayTimeout, "kubernetes_timeout"},
		{"API server timeout", apierrors.NewServerTimeout(pods, secret, 1), http.StatusGatewayTimeout, "kubernetes_timeout"},
		{"service unavailable", apierrors.NewServiceUnavailable(secret), http.StatusServiceUnavailable, "kubernetes_unavailable"},
		{"connection refused", transportError(refused), http.StatusServiceUnavailable, "kubernetes_unavailable"},
		{"DNS failure", transportError(&net.DNSError{Err: "no such host", Name: secret}), http.StatusServiceUnavailable, "kubernetes_unavailable"},
		{"API internal error", apierrors.NewInternalError(errors.New(secret)), http.StatusBadGateway, "kubernetes_error"},
		{"unknown error", errors.New(secret), http.StatusBadGateway, "kubernetes_error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			status, code, message := kubernetes.MapError(tc.err)

			if status != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, status)
			}
			if code != tc.wantCode {
				t.Errorf("expected code %q, got %q", tc.wantCode, code)
			}
			if message == "" {
				t.Error("expected a message")
			}
			for _, unsafe := range []string{secret, "10.0.0.1", "https://", "goroutine"} {
				if strings.Contains(message, unsafe) {
					t.Errorf("expected message not to contain %q, got %q", unsafe, message)
				}
			}

			// Wrapping must change neither the classification nor the static message.
			wrapped := fmt.Errorf("get server version from %s: %w", apiURL, tc.err)
			gotStatus, gotCode, gotMessage := kubernetes.MapError(wrapped)
			if gotStatus != status || gotCode != code || gotMessage != message {
				t.Errorf(
					"expected wrapped error to map to (%d, %q, %q), got (%d, %q, %q)",
					status, code, message, gotStatus, gotCode, gotMessage,
				)
			}
		})
	}
}
