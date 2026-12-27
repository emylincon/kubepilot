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
		{"minimum Kubernetes timeout", "KUBERNETES_REQUEST_TIMEOUT_SECONDS", "1"},
		{"Kubernetes timeout below default write timeout", "KUBERNETES_REQUEST_TIMEOUT_SECONDS", "19"},
		{"informer resync disabled", "KUBERNETES_INFORMER_RESYNC_SECONDS", "0"},
		{"maximum informer resync", "KUBERNETES_INFORMER_RESYNC_SECONDS", "86400"},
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
		{"invalid Kubernetes mode", "KUBERNETES_MODE", "remote", "must be one of"},
		{"blank Kubernetes mode", "KUBERNETES_MODE", "  ", "must not be empty"},
		{"blank kubeconfig path", "KUBECONFIG", "", "must not be empty"},
		{"blank Kubernetes context", "KUBERNETES_CONTEXT", " ", "must not be empty"},
		{"blank cluster name", "CLUSTER_NAME", "", "must not be empty"},
		{"zero Kubernetes timeout", "KUBERNETES_REQUEST_TIMEOUT_SECONDS", "0", "must be between"},
		{"Kubernetes timeout above max", "KUBERNETES_REQUEST_TIMEOUT_SECONDS", "61", "must be between"},
		{"non-integer Kubernetes timeout", "KUBERNETES_REQUEST_TIMEOUT_SECONDS", "5s", "must be an integer"},
		{"negative informer resync", "KUBERNETES_INFORMER_RESYNC_SECONDS", "-1", "must be between"},
		{"informer resync above max", "KUBERNETES_INFORMER_RESYNC_SECONDS", "86401", "must be between"},
		{"non-integer informer resync", "KUBERNETES_INFORMER_RESYNC_SECONDS", "5m", "must be an integer"},
		{"blank informer resync", "KUBERNETES_INFORMER_RESYNC_SECONDS", " ", "must not be empty"},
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

func TestLoadKubernetesDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(mapLookup(map[string]string{"CLUSTER_ID": "kind-dev"}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.KubernetesMode != "kubeconfig" {
		t.Errorf("expected kubeconfig mode, got %q", cfg.KubernetesMode)
	}
	if cfg.KubeconfigPath != "" {
		t.Errorf("expected no kubeconfig path, got %q", cfg.KubeconfigPath)
	}
	if cfg.KubernetesContext != "" {
		t.Errorf("expected no Kubernetes context, got %q", cfg.KubernetesContext)
	}
	if cfg.ClusterName != "kind-dev" {
		t.Errorf("expected cluster name to default to the cluster ID, got %q", cfg.ClusterName)
	}
	if cfg.KubernetesRequestTimeout() != 5*time.Second {
		t.Errorf("expected 5s Kubernetes request timeout, got %v", cfg.KubernetesRequestTimeout())
	}
}

func TestLoadKubernetesCustomValues(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load(mapLookup(map[string]string{
		"KUBECONFIG":                         " /home/dev/.kube/config ",
		"KUBERNETES_CONTEXT":                 " kind-kubepilot ",
		"CLUSTER_NAME":                       " Local Kind ",
		"KUBERNETES_REQUEST_TIMEOUT_SECONDS": "12",
	}))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.KubeconfigPath != "/home/dev/.kube/config" {
		t.Errorf("expected trimmed kubeconfig path, got %q", cfg.KubeconfigPath)
	}
	if cfg.KubernetesContext != "kind-kubepilot" {
		t.Errorf("expected trimmed Kubernetes context, got %q", cfg.KubernetesContext)
	}
	if cfg.ClusterName != "Local Kind" {
		t.Errorf("expected cluster name Local Kind, got %q", cfg.ClusterName)
	}
	if cfg.KubernetesRequestTimeout() != 12*time.Second {
		t.Errorf("expected 12s Kubernetes request timeout, got %v", cfg.KubernetesRequestTimeout())
	}
}

func TestLoadKubernetesInformerResync(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		env         map[string]string
		wantSeconds int
		want        time.Duration
	}{
		{"default", map[string]string{}, 300, 5 * time.Minute},
		{"disabled", map[string]string{"KUBERNETES_INFORMER_RESYNC_SECONDS": "0"}, 0, 0},
		{"custom", map[string]string{"KUBERNETES_INFORMER_RESYNC_SECONDS": " 45 "}, 45, 45 * time.Second},
		{"maximum", map[string]string{"KUBERNETES_INFORMER_RESYNC_SECONDS": "86400"}, 86400, 24 * time.Hour},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg, err := config.Load(mapLookup(tc.env))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if cfg.KubernetesInformerResyncSeconds != tc.wantSeconds {
				t.Errorf("expected %d resync seconds, got %d", tc.wantSeconds, cfg.KubernetesInformerResyncSeconds)
			}
			if got := cfg.KubernetesInformerResync(); got != tc.want {
				t.Errorf("expected resync period %v, got %v", tc.want, got)
			}
		})
	}
}

func TestLoadNormalizesKubernetesMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		value string
		want  string
	}{
		{"kubeconfig", "kubeconfig"},
		{" KubeConfig ", "kubeconfig"},
		{"incluster", "incluster"},
		{" InCluster ", "incluster"},
	}

	for _, tc := range tests {
		t.Run(tc.value, func(t *testing.T) {
			t.Parallel()

			cfg, err := config.Load(mapLookup(map[string]string{"KUBERNETES_MODE": tc.value}))
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if string(cfg.KubernetesMode) != tc.want {
				t.Errorf("expected mode %q, got %q", tc.want, cfg.KubernetesMode)
			}
		})
	}
}

func TestLoadRejectsKubeconfigSettingsInClusterMode(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"KUBECONFIG", "KUBERNETES_CONTEXT"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			_, err := config.Load(mapLookup(map[string]string{"KUBERNETES_MODE": "incluster", key: "value"}))
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			for _, want := range []string{key, "KUBERNETES_MODE"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("expected error to mention %s, got %q", want, err)
				}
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
