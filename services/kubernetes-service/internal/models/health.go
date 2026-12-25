// Package models defines internal models and API response payloads.
package models

// HealthResponse is returned by the liveness endpoint.
type HealthResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	ClusterID string `json:"cluster_id"`
	Timestamp string `json:"timestamp"`
}

// ReadinessResponse is returned by the readiness endpoint when the service can accept traffic.
type ReadinessResponse struct {
	Status    string `json:"status"`
	Service   string `json:"service"`
	ClusterID string `json:"cluster_id"`
	Timestamp string `json:"timestamp"`
}

// ErrorResponse wraps a structured API error payload.
type ErrorResponse struct {
	Error APIError `json:"error"`
}

// APIError represents a stable, user-safe error returned by HTTP handlers.
type APIError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}
