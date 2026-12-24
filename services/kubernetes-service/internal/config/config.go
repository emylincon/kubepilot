// Package config loads and validates runtime configuration for the Kubernetes service.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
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
	defaultReadHeaderTimeoutSeconds = 5
	defaultReadTimeoutSeconds       = 15
	defaultWriteTimeoutSeconds      = 30
	defaultIdleTimeoutSeconds       = 60
	defaultShutdownTimeoutSeconds   = 10

	minPort = 1
	maxPort = 65535
)

// Config holds the validated startup configuration for the Kubernetes service.
type Config struct {
	Host                     string
	Port                     int
	LogLevel                 slog.Level
	ClusterID                string
	ReadHeaderTimeoutSeconds int
	ReadTimeoutSeconds       int
	WriteTimeoutSeconds      int
	IdleTimeoutSeconds       int
	ShutdownTimeoutSeconds   int
}

// LookupFunc resolves an environment variable by name.
type LookupFunc func(key string) (string, bool)

// LoadFromEnv reads and validates configuration from process environment variables.
func LoadFromEnv() (Config, error) {
	return Load(os.LookupEnv)
}

// Load reads and validates configuration using the provided lookup function.
func Load(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		return Config{}, errors.New("config lookup function is required")
	}

	var errs []error

	host := getString(lookup, "K8S_SERVICE_HOST", defaultHost)
	if strings.TrimSpace(host) == "" {
		errs = append(errs, errors.New("K8S_SERVICE_HOST must not be empty"))
	}

	port, err := getInt(lookup, "K8S_SERVICE_PORT", defaultPort)
	if err != nil {
		errs = append(errs, err)
	} else if port < minPort || port > maxPort {
		errs = append(errs, fmt.Errorf("K8S_SERVICE_PORT must be between %d and %d, got %d", minPort, maxPort, port))
	}

	logLevelRaw := getString(lookup, "LOG_LEVEL", defaultLogLevel)
	logLevel, err := parseLogLevel(logLevelRaw)
	if err != nil {
		errs = append(errs, err)
	}

	clusterID := getString(lookup, "CLUSTER_ID", defaultClusterID)
	if strings.TrimSpace(clusterID) == "" {
		errs = append(errs, errors.New("CLUSTER_ID must not be empty"))
	}

	readHeaderTimeout, err := getPositiveInt(lookup, "HTTP_READ_HEADER_TIMEOUT_SECONDS", defaultReadHeaderTimeoutSeconds)
	if err != nil {
		errs = append(errs, err)
	}

	readTimeout, err := getPositiveInt(lookup, "HTTP_READ_TIMEOUT_SECONDS", defaultReadTimeoutSeconds)
	if err != nil {
		errs = append(errs, err)
	}

	writeTimeout, err := getPositiveInt(lookup, "HTTP_WRITE_TIMEOUT_SECONDS", defaultWriteTimeoutSeconds)
	if err != nil {
		errs = append(errs, err)
	}

	idleTimeout, err := getPositiveInt(lookup, "HTTP_IDLE_TIMEOUT_SECONDS", defaultIdleTimeoutSeconds)
	if err != nil {
		errs = append(errs, err)
	}

	shutdownTimeout, err := getPositiveInt(lookup, "HTTP_SHUTDOWN_TIMEOUT_SECONDS", defaultShutdownTimeoutSeconds)
	if err != nil {
		errs = append(errs, err)
	}

	if len(errs) > 0 {
		return Config{}, fmt.Errorf("invalid configuration: %w", errors.Join(errs...))
	}

	return Config{
		Host:                     host,
		Port:                     port,
		LogLevel:                 logLevel,
		ClusterID:                clusterID,
		ReadHeaderTimeoutSeconds: readHeaderTimeout,
		ReadTimeoutSeconds:       readTimeout,
		WriteTimeoutSeconds:      writeTimeout,
		IdleTimeoutSeconds:       idleTimeout,
		ShutdownTimeoutSeconds:   shutdownTimeout,
	}, nil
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

// ShutdownTimeout returns the configured graceful shutdown timeout.
func (c Config) ShutdownTimeout() time.Duration {
	return time.Duration(c.ShutdownTimeoutSeconds) * time.Second
}

func getString(lookup LookupFunc, key, fallback string) string {
	value, ok := lookup(key)
	if !ok {
		return fallback
	}
	return value
}

func getInt(lookup LookupFunc, key string, fallback int) (int, error) {
	value, ok := lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return parsed, nil
}

func getPositiveInt(lookup LookupFunc, key string, fallback int) (int, error) {
	parsed, err := getInt(lookup, key, fallback)
	if err != nil {
		return 0, err
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be greater than 0, got %d", key, parsed)
	}
	return parsed, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error; got %q", raw)
	}
}
