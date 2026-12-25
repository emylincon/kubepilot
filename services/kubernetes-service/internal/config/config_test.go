package config_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
)

func mapLookup(values map[string]string) config.LookupFunc {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(mapLookup(map[string]string{}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.Address() != "0.0.0.0:8080" {
		t.Errorf("expected address 0.0.0.0:8080, got %q", cfg.Address())
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("expected info log level, got %v", cfg.LogLevel)
	}
	if cfg.ClusterID != "local" {
		t.Errorf("expected cluster_id local, got %q", cfg.ClusterID)
	}
	if cfg.ReadHeaderTimeout() != 5*time.Second {
		t.Errorf("expected 5s read header timeout, got %v", cfg.ReadHeaderTimeout())
	}
	if cfg.ReadTimeout() != 15*time.Second {
		t.Errorf("expected 15s read timeout, got %v", cfg.ReadTimeout())
	}
	if cfg.WriteTimeout() != 20*time.Second {
		t.Errorf("expected 20s write timeout, got %v", cfg.WriteTimeout())
	}
	if cfg.IdleTimeout() != 60*time.Second {
		t.Errorf("expected 60s idle timeout, got %v", cfg.IdleTimeout())
	}
	if cfg.ShutdownDrainDelay() != 5*time.Second {
		t.Errorf("expected 5s shutdown drain delay, got %v", cfg.ShutdownDrainDelay())
	}
	if cfg.ShutdownTimeout() != 20*time.Second {
		t.Errorf("expected 20s shutdown timeout, got %v", cfg.ShutdownTimeout())
	}
}

func TestLoadCustomValues(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(mapLookup(map[string]string{
		"K8S_SERVICE_HOST":                 "127.0.0.1",
		"K8S_SERVICE_PORT":                 "9090",
		"LOG_LEVEL":                        "debug",
		"CLUSTER_ID":                       "kind-dev",
		"HTTP_READ_HEADER_TIMEOUT_SECONDS": "3",
		"HTTP_READ_TIMEOUT_SECONDS":        "10",
		"HTTP_WRITE_TIMEOUT_SECONDS":       "20",
		"HTTP_IDLE_TIMEOUT_SECONDS":        "45",
		"HTTP_SHUTDOWN_TIMEOUT_SECONDS":    "25",
	}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if cfg.Address() != "127.0.0.1:9090" {
		t.Errorf("expected address 127.0.0.1:9090, got %q", cfg.Address())
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Errorf("expected debug log level, got %v", cfg.LogLevel)
	}
	if cfg.ClusterID != "kind-dev" {
		t.Errorf("expected cluster_id kind-dev, got %q", cfg.ClusterID)
	}
	if cfg.ShutdownTimeout() != 25*time.Second {
		t.Errorf("expected 25s shutdown timeout, got %v", cfg.ShutdownTimeout())
	}
}

func TestLoadTrimsWhitespace(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(mapLookup(map[string]string{
		"K8S_SERVICE_HOST": " 127.0.0.1 ",
		"K8S_SERVICE_PORT": " 9090 ",
		"LOG_LEVEL":        " WARN ",
		"CLUSTER_ID":       " kind-dev ",
	}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.Address() != "127.0.0.1:9090" {
		t.Errorf("expected address 127.0.0.1:9090, got %q", cfg.Address())
	}
	if cfg.LogLevel != slog.LevelWarn {
		t.Errorf("expected warn log level, got %v", cfg.LogLevel)
	}
	if cfg.ClusterID != "kind-dev" {
		t.Errorf("expected cluster_id kind-dev, got %q", cfg.ClusterID)
	}
}

func TestLoadAcceptsBoundaryValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		key   string
		value string
	}{
		{"minimum port", "K8S_SERVICE_PORT", "1"},
		{"maximum port", "K8S_SERVICE_PORT", "65535"},
		{"minimum idle timeout", "HTTP_IDLE_TIMEOUT_SECONDS", "1"},
		{"maximum idle timeout", "HTTP_IDLE_TIMEOUT_SECONDS", "3600"},
		{"no drain delay", "HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS", "0"},
		{"shutdown timeout equal to write timeout", "HTTP_SHUTDOWN_TIMEOUT_SECONDS", "20"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := config.Load(mapLookup(map[string]string{tc.key: tc.value})); err != nil {
				t.Fatalf("expected %s=%s to be accepted, got %v", tc.key, tc.value, err)
			}
		})
	}
}

func TestLoadValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		key     string
		value   string
		message string
	}{
		{"blank host", "K8S_SERVICE_HOST", "   ", "must not be empty"},
		{"blank port", "K8S_SERVICE_PORT", "", "must not be empty"},
		{"non-integer port", "K8S_SERVICE_PORT", "abc", "must be an integer"},
		{"port zero", "K8S_SERVICE_PORT", "0", "must be between"},
		{"port above max", "K8S_SERVICE_PORT", "65536", "must be between"},
		{"invalid log level", "LOG_LEVEL", "verbose", "must be one of"},
		{"blank log level", "LOG_LEVEL", "", "must not be empty"},
		{"blank cluster id", "CLUSTER_ID", "", "must not be empty"},
		{"zero shutdown timeout", "HTTP_SHUTDOWN_TIMEOUT_SECONDS", "0", "must be between"},
		{"negative read timeout", "HTTP_READ_TIMEOUT_SECONDS", "-5", "must be between"},
		{"non-integer read timeout", "HTTP_READ_TIMEOUT_SECONDS", "5s", "must be an integer"},
		{"timeout above max", "HTTP_IDLE_TIMEOUT_SECONDS", "3601", "must be between"},
		{"timeout overflowing duration", "HTTP_IDLE_TIMEOUT_SECONDS", "9223372037", "must be between"},
		{"negative drain delay", "HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS", "-1", "must be between"},
		{"header timeout above read timeout", "HTTP_READ_HEADER_TIMEOUT_SECONDS", "16", "must not exceed"},
		{"shutdown timeout below write timeout", "HTTP_SHUTDOWN_TIMEOUT_SECONDS", "19", "must not be less than"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := config.Load(mapLookup(map[string]string{tc.key: tc.value}))
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			if want := tc.key + " " + tc.message; !strings.Contains(err.Error(), want) {
				t.Errorf("expected error to contain %q, got %q", want, err)
			}
		})
	}
}

func TestLoadReportsAllErrorsTogether(t *testing.T) {
	t.Parallel()

	_, err := config.Load(mapLookup(map[string]string{
		"K8S_SERVICE_PORT": "abc",
		"LOG_LEVEL":        "verbose",
		"CLUSTER_ID":       "",
	}))
	if err == nil {
		t.Fatal("expected validation error, got nil")
	}
	for _, key := range []string{"K8S_SERVICE_PORT", "LOG_LEVEL", "CLUSTER_ID"} {
		if !strings.Contains(err.Error(), key) {
			t.Errorf("expected error to mention %s, got %q", key, err)
		}
	}
}

func TestLoadNilLookup(t *testing.T) {
	t.Parallel()

	if _, err := config.Load(nil); err == nil {
		t.Fatal("expected error for nil lookup function, got nil")
	}
}
