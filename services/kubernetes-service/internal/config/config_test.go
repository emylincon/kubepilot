package config_test

import (
	"log/slog"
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
	if cfg.WriteTimeout() != 30*time.Second {
		t.Errorf("expected 30s write timeout, got %v", cfg.WriteTimeout())
	}
	if cfg.IdleTimeout() != 60*time.Second {
		t.Errorf("expected 60s idle timeout, got %v", cfg.IdleTimeout())
	}
	if cfg.ShutdownTimeout() != 10*time.Second {
		t.Errorf("expected 10s shutdown timeout, got %v", cfg.ShutdownTimeout())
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
		"HTTP_SHUTDOWN_TIMEOUT_SECONDS":    "12",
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
	if cfg.ShutdownTimeout() != 12*time.Second {
		t.Errorf("expected 12s shutdown timeout, got %v", cfg.ShutdownTimeout())
	}
}

func TestLoadValidationErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		values map[string]string
	}{
		{
			name:   "empty host",
			values: map[string]string{"K8S_SERVICE_HOST": "   "},
		},
		{
			name:   "non-integer port",
			values: map[string]string{"K8S_SERVICE_PORT": "abc"},
		},
		{
			name:   "port zero",
			values: map[string]string{"K8S_SERVICE_PORT": "0"},
		},
		{
			name:   "port above max",
			values: map[string]string{"K8S_SERVICE_PORT": "70000"},
		},
		{
			name:   "invalid log level",
			values: map[string]string{"LOG_LEVEL": "verbose"},
		},
		{
			name:   "empty cluster id",
			values: map[string]string{"CLUSTER_ID": ""},
		},
		{
			name:   "non-positive shutdown timeout",
			values: map[string]string{"HTTP_SHUTDOWN_TIMEOUT_SECONDS": "0"},
		},
		{
			name:   "negative read timeout",
			values: map[string]string{"HTTP_READ_TIMEOUT_SECONDS": "-5"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := config.Load(mapLookup(tc.values)); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLoadNilLookup(t *testing.T) {
	t.Parallel()

	if _, err := config.Load(nil); err == nil {
		t.Fatal("expected error for nil lookup function, got nil")
	}
}
