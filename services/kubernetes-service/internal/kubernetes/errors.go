package kubernetes

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

const (
	// StatusClientClosedRequest is the non-standard HTTP status code used when the
	// client closes the connection or cancels the request before a response is sent.
	StatusClientClosedRequest = 499

	// ErrorCodeCancelled indicates the client cancelled the request before completion.
	ErrorCodeCancelled = "request_cancelled"
	// ErrorCodeUnauthorized indicates the service's Kubernetes credentials were rejected.
	ErrorCodeUnauthorized = "kubernetes_unauthorized"
	// ErrorCodeForbidden indicates the service lacks RBAC permission for the requested resource.
	ErrorCodeForbidden = "kubernetes_forbidden"
	// ErrorCodeNotFound indicates the requested Kubernetes resource was not found.
	ErrorCodeNotFound = "kubernetes_not_found"
	// ErrorCodeTimeout indicates a Kubernetes API request timed out.
	ErrorCodeTimeout = "kubernetes_timeout"
	// ErrorCodeUnavailable indicates the Kubernetes API could not be reached.
	ErrorCodeUnavailable = "kubernetes_unavailable"
	// ErrorCodeUpstream indicates an unexpected Kubernetes API error.
	ErrorCodeUpstream = "kubernetes_error"
)

// MapError translates a Kubernetes API or transport error into an HTTP status code, a stable
// machine-readable error code and a static, user-safe message. Raw upstream error strings are
// never returned so that credentials, internal URLs and stack traces cannot leak.
func MapError(err error) (int, string, string) {
	switch {
	case apierrors.IsUnauthorized(err):
		return http.StatusUnauthorized, ErrorCodeUnauthorized, "Kubernetes API authentication failed."
	case apierrors.IsForbidden(err):
		return http.StatusForbidden, ErrorCodeForbidden, "Access to the requested Kubernetes resource is forbidden."
	case apierrors.IsNotFound(err):
		return http.StatusNotFound, ErrorCodeNotFound, "The requested Kubernetes resource was not found."
	case errors.Is(err, context.Canceled):
		return StatusClientClosedRequest, ErrorCodeCancelled, "The request was cancelled."
	case isTimeoutError(err):
		return http.StatusGatewayTimeout, ErrorCodeTimeout, "The Kubernetes API request timed out."
	case isUnavailableError(err):
		return http.StatusServiceUnavailable, ErrorCodeUnavailable, "The Kubernetes API is currently unavailable."
	default:
		return http.StatusBadGateway, ErrorCodeUpstream, "An upstream Kubernetes API error occurred."
	}
}

// ErrorReason returns a fixed, log-safe failure category for err without exposing raw error text,
// credentials or internal URLs.
func ErrorReason(err error) string {
	switch {
	case apierrors.IsUnauthorized(err):
		return "unauthorized"
	case apierrors.IsForbidden(err):
		return "forbidden"
	case apierrors.IsNotFound(err):
		return "not_found"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case isTimeoutError(err):
		return "timeout"
	case apierrors.IsServiceUnavailable(err):
		return "service_unavailable"
	default:
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			return "dns"
		}
		var opErr *net.OpError
		if errors.As(err, &opErr) {
			return "network"
		}
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return "transport"
		}
		return "upstream"
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || apierrors.IsTimeout(err) || apierrors.IsServerTimeout(err) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func isUnavailableError(err error) bool {
	if apierrors.IsServiceUnavailable(err) {
		return true
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return true
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr)
}
