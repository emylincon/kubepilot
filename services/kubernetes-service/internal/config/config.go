// Package config loads and validates runtime configuration for the Kubernetes service.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	// ServiceName is the canonical name of this service used in logs and health responses.
	ServiceName = "kubernetes-service"

	defaultHost                     = "0.0.0.0"
	defaultPort                     = 8080
	defaultLogLevel                 = "info"
	defaultClusterID                = "local"
	defaultKubernetesMode           = "kubeconfig"
	defaultReadHeaderTimeoutSeconds = 5
	defaultReadTimeoutSeconds       = 15
	defaultWriteTimeoutSeconds      = 20
	defaultIdleTimeoutSeconds       = 60

	// The default drain delay and shutdown timeout total 25 seconds, which fits inside the
	// default Kubernetes terminationGracePeriodSeconds of 30.
	defaultShutdownDrainDelaySeconds       = 5
	defaultShutdownTimeoutSeconds          = 20
	defaultKubernetesRequestTimeoutSeconds = 5
	defaultKubernetesInformerResyncSeconds = 300

	minPort = 1
	maxPort = 65535

	// maxTimeoutSeconds also keeps conversions to time.Duration from overflowing.
	maxTimeoutSeconds                  = 3600
	maxKubernetesRequestTimeoutSeconds = 60
	maxKubernetesInformerResyncSeconds = 86400

	// KubernetesModeKubeconfig connects using a kubeconfig file or default loading rules.
	KubernetesModeKubeconfig = "kubeconfig"
	// KubernetesModeInCluster connects using the pod's mounted service account credentials.
	KubernetesModeInCluster = "incluster"
)

// Config holds the validated startup configuration for the Kubernetes service.
type Config struct {
	Host                            string
	Port                            int
	LogLevel                        slog.Level
	ClusterID                       string
	ClusterName                     string
	KubernetesMode                  string
	KubeconfigPath                  string
	KubernetesContext               string
	KubernetesRequestTimeoutSeconds int
	KubernetesInformerResyncSeconds int
	ReadHeaderTimeoutSeconds        int
	ReadTimeoutSeconds              int
	WriteTimeoutSeconds             int
	IdleTimeoutSeconds              int
	ShutdownDrainDelaySeconds       int
	ShutdownTimeoutSeconds          int
}

// LookupFunc resolves an environment variable by name.
type LookupFunc func(key string) (string, bool)

// Load reads and validates configuration using the provided lookup function.
// Surrounding whitespace is trimmed. Unset variables use their defaults, while variables that are
// set but blank are rejected. All validation failures are reported in one error.
func Load(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		return Config{}, errors.New("config lookup function is required")
	}

	env := &envReader{lookup: lookup}
	clusterID := env.text("CLUSTER_ID", defaultClusterID)
	cfg := Config{
		Host:                            env.text("K8S_SERVICE_HOST", defaultHost),
		Port:                            env.integer("K8S_SERVICE_PORT", defaultPort, minPort, maxPort),
		LogLevel:                        env.logLevel("LOG_LEVEL", defaultLogLevel),
		ClusterID:                       clusterID,
		ClusterName:                     env.text("CLUSTER_NAME", clusterID),
		KubernetesMode:                  env.kubernetesMode("KUBERNETES_MODE", defaultKubernetesMode),
		KubeconfigPath:                  env.optionalText("KUBECONFIG"),
		KubernetesContext:               env.optionalText("KUBERNETES_CONTEXT"),
		KubernetesRequestTimeoutSeconds: env.integer("KUBERNETES_REQUEST_TIMEOUT_SECONDS", defaultKubernetesRequestTimeoutSeconds, 1, maxKubernetesRequestTimeoutSeconds),
		KubernetesInformerResyncSeconds: env.integer("KUBERNETES_INFORMER_RESYNC_SECONDS", defaultKubernetesInformerResyncSeconds, 0, maxKubernetesInformerResyncSeconds),
		ReadHeaderTimeoutSeconds:        env.integer("HTTP_READ_HEADER_TIMEOUT_SECONDS", defaultReadHeaderTimeoutSeconds, 1, maxTimeoutSeconds),
		ReadTimeoutSeconds:              env.integer("HTTP_READ_TIMEOUT_SECONDS", defaultReadTimeoutSeconds, 1, maxTimeoutSeconds),
		WriteTimeoutSeconds:             env.integer("HTTP_WRITE_TIMEOUT_SECONDS", defaultWriteTimeoutSeconds, 1, maxTimeoutSeconds),
		IdleTimeoutSeconds:              env.integer("HTTP_IDLE_TIMEOUT_SECONDS", defaultIdleTimeoutSeconds, 1, maxTimeoutSeconds),
		ShutdownDrainDelaySeconds:       env.integer("HTTP_SHUTDOWN_DRAIN_DELAY_SECONDS", defaultShutdownDrainDelaySeconds, 0, maxTimeoutSeconds),
		ShutdownTimeoutSeconds:          env.integer("HTTP_SHUTDOWN_TIMEOUT_SECONDS", defaultShutdownTimeoutSeconds, 1, maxTimeoutSeconds),
	}

	// Relationships are only meaningful once every individual value is valid.
	if len(env.errs) == 0 {
		if cfg.ReadHeaderTimeoutSeconds > cfg.ReadTimeoutSeconds {
			env.errs = append(env.errs, errors.New("HTTP_READ_HEADER_TIMEOUT_SECONDS must not exceed HTTP_READ_TIMEOUT_SECONDS"))
		}
		if cfg.ShutdownTimeoutSeconds < cfg.WriteTimeoutSeconds {
			env.errs = append(env.errs, errors.New("HTTP_SHUTDOWN_TIMEOUT_SECONDS must not be less than HTTP_WRITE_TIMEOUT_SECONDS"))
		}
		if cfg.KubernetesRequestTimeoutSeconds >= cfg.WriteTimeoutSeconds {
			env.errs = append(env.errs, errors.New("KUBERNETES_REQUEST_TIMEOUT_SECONDS must be less than HTTP_WRITE_TIMEOUT_SECONDS"))
		}
		if cfg.KubernetesMode == KubernetesModeInCluster {
			if cfg.KubeconfigPath != "" {
				env.errs = append(env.errs, errors.New("KUBECONFIG must not be set when KUBERNETES_MODE is incluster"))
			}
			if cfg.KubernetesContext != "" {
				env.errs = append(env.errs, errors.New("KUBERNETES_CONTEXT must not be set when KUBERNETES_MODE is incluster"))
			}
		}
	}

	if len(env.errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(env.errs...))
	}
	return cfg, nil
}

// Address returns the host:port listen address for the HTTP server.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// ReadHeaderTimeout returns the configured HTTP read header timeout.
func (c Config) ReadHeaderTimeout() time.Duration {
	return time.Duration(c.ReadHeaderTimeoutSeconds) * time.Second
}

// ReadTimeout returns the configured HTTP read timeout.
func (c Config) ReadTimeout() time.Duration {
	return time.Duration(c.ReadTimeoutSeconds) * time.Second
}

// WriteTimeout returns the configured HTTP write timeout.
func (c Config) WriteTimeout() time.Duration {
	return time.Duration(c.WriteTimeoutSeconds) * time.Second
}

// IdleTimeout returns the configured HTTP idle timeout.
func (c Config) IdleTimeout() time.Duration {
	return time.Duration(c.IdleTimeoutSeconds) * time.Second
}

// ShutdownDrainDelay returns how long to keep serving after readiness is withdrawn, so that load
// balancers can stop routing traffic before the listener closes.
func (c Config) ShutdownDrainDelay() time.Duration {
	return time.Duration(c.ShutdownDrainDelaySeconds) * time.Second
}

// ShutdownTimeout returns how long in-flight requests may take to finish once the listener closes.
func (c Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.ShutdownTimeoutSeconds) * time.Second
}

// KubernetesRequestTimeout returns the configured per-request timeout for Kubernetes API calls.
func (c Config) KubernetesRequestTimeout() time.Duration {
	return time.Duration(c.KubernetesRequestTimeoutSeconds) * time.Second
}

// KubernetesInformerResync returns the configured resync period for Kubernetes informers.
// A zero duration disables periodic resyncs.
func (c Config) KubernetesInformerResync() time.Duration {
	return time.Duration(c.KubernetesInformerResyncSeconds) * time.Second
}

// envReader reads typed variables and accumulates errors so they can be reported together.
type envReader struct {
	lookup LookupFunc
	errs   []error
}

func (e *envReader) text(key, fallback string) string {
	value, ok := e.lookup(key)
	if !ok {
		return fallback
	}
	value = strings.TrimSpace(value)
	if value == "" {
		e.errs = append(e.errs, fmt.Errorf("%s must not be empty", key))
	}
	return value
}

func (e *envReader) optionalText(key string) string {
	value, ok := e.lookup(key)
	if !ok {
		return ""
	}
	value = strings.TrimSpace(value)
	if value == "" {
		e.errs = append(e.errs, fmt.Errorf("%s must not be empty", key))
	}
	return value
}

func (e *envReader) kubernetesMode(key, fallback string) string {
	raw := e.text(key, fallback)
	switch strings.ToLower(raw) {
	case "":
		return ""
	case KubernetesModeKubeconfig:
		return KubernetesModeKubeconfig
	case KubernetesModeInCluster:
		return KubernetesModeInCluster
	default:
		e.errs = append(e.errs, fmt.Errorf("%s must be one of %s, %s; got %q", key, KubernetesModeKubeconfig, KubernetesModeInCluster, raw))
		return ""
	}
}

func (e *envReader) integer(key string, fallback, minimum, maximum int) int {
	raw := e.text(key, strconv.Itoa(fallback))
	if raw == "" {
		return 0
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		e.errs = append(e.errs, fmt.Errorf("%s must be an integer: %w", key, err))
		return 0
	}
	if parsed < minimum || parsed > maximum {
		e.errs = append(e.errs, fmt.Errorf("%s must be between %d and %d, got %d", key, minimum, maximum, parsed))
	}
	return parsed
}

func (e *envReader) logLevel(key, fallback string) slog.Level {
	raw := e.text(key, fallback)
	switch strings.ToLower(raw) {
	case "":
		return 0
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		e.errs = append(e.errs, fmt.Errorf("%s must be one of debug, info, warn, error; got %q", key, raw))
		return 0
	}
}
