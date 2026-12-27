package kubernetes_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
)

// testTimeout only bounds a hung test; no assertion depends on it elapsing.
const testTimeout = 10 * time.Second

func TestClientReportsReachableCluster(t *testing.T) {
	t.Parallel()

	clientset := fake.NewSimpleClientset()
	clientset.Discovery().(*fakediscovery.FakeDiscovery).FakedServerVersion = &version.Info{GitVersion: "v1.34.0"}
	client := kubernetes.NewClient(clientset, testTimeout)

	got, err := client.ServerVersion(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got != "v1.34.0" {
		t.Errorf("expected version v1.34.0, got %q", got)
	}
	if err := client.CheckHealth(context.Background()); err != nil {
		t.Errorf("expected healthy cluster, got %v", err)
	}
}

func TestClientExposesClientset(t *testing.T) {
	t.Parallel()

	clientset := fake.NewSimpleClientset()

	if got := kubernetes.NewClient(clientset, testTimeout).Clientset(); got != clientset {
		t.Errorf("expected the clientset passed to NewClient, got %v", got)
	}
}

func TestNewClientFromConfigDisablesTimeoutOnWatchClientset(t *testing.T) {
	t.Parallel()

	kubeconfigPath := writeKubeconfig(t)
	cfg := config.Config{
		KubernetesMode:                  config.KubernetesModeKubeconfig,
		KubeconfigPath:                  kubeconfigPath,
		KubernetesRequestTimeoutSeconds: 7,
	}

	client, err := kubernetes.NewClientFromConfig(cfg)
	if err != nil {
		t.Fatalf("NewClientFromConfig returned error: %v", err)
	}

	reqRC, ok := client.Clientset().CoreV1().RESTClient().(*rest.RESTClient)
	if !ok {
		t.Fatalf("expected *rest.RESTClient for request clientset, got %T", client.Clientset().CoreV1().RESTClient())
	}
	if reqRC.Client == nil || reqRC.Client.Timeout != 7*time.Second {
		t.Errorf("expected request clientset timeout 7s, got %v", reqRC.Client)
	}

	watchRC, ok := client.WatchClientset().CoreV1().RESTClient().(*rest.RESTClient)
	if !ok {
		t.Fatalf("expected *rest.RESTClient for watch clientset, got %T", client.WatchClientset().CoreV1().RESTClient())
	}
	if watchRC.Client != nil && watchRC.Client.Timeout != 0 {
		t.Errorf("expected no timeout on watch clientset, got %v", watchRC.Client.Timeout)
	}
}

func TestClientPreservesAPIErrors(t *testing.T) {
	t.Parallel()

	clientset := fake.NewSimpleClientset()
	clientset.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewUnauthorized("token expired")
	})
	client := kubernetes.NewClient(clientset, testTimeout)

	if got, err := client.ServerVersion(context.Background()); !apierrors.IsUnauthorized(err) || got != "" {
		t.Errorf("expected unauthorized error and no version, got %q and %v", got, err)
	}
	if err := client.CheckHealth(context.Background()); !apierrors.IsUnauthorized(err) {
		t.Errorf("expected unauthorized error, got %v", err)
	}
}

func TestClientBoundsUnresponsiveServer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		clientTimeout time.Duration
		isCancelled   bool
		want          error
	}{
		{"configured timeout", 20 * time.Millisecond, false, context.DeadlineExceeded},
		{"caller cancellation", testTimeout, true, context.Canceled},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			release := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
			t.Cleanup(server.Close)
			t.Cleanup(func() { close(release) })
			clientset, err := clientgo.NewForConfig(&rest.Config{Host: server.URL})
			if err != nil {
				t.Fatalf("failed to create clientset: %v", err)
			}
			client := kubernetes.NewClient(clientset, tc.clientTimeout)

			// The outer deadline stops an unbounded implementation from hanging the test.
			ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
			defer cancel()
			if tc.isCancelled {
				cancel()
			}

			if err := client.CheckHealth(ctx); !errors.Is(err, tc.want) {
				t.Errorf("expected CheckHealth error %v, got %v", tc.want, err)
			}
			if _, err := client.ServerVersion(ctx); !errors.Is(err, tc.want) {
				t.Errorf("expected ServerVersion error %v, got %v", tc.want, err)
			}
			if !tc.isCancelled && ctx.Err() != nil {
				t.Error("expected the client timeout to apply before the caller's deadline")
			}
		})
	}
}

// newVersionServer serves /version over TLS and rejects requests without the expected bearer token.
func newVersionServer(t *testing.T, gitVersion, token string) string {
	t.Helper()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, fmt.Sprintf(`{"gitVersion":%q}`, gitVersion))
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// writeKubeconfig writes a kubeconfig with contexts "first" (current) and "second".
func writeKubeconfig(t *testing.T) string {
	t.Helper()

	contents := fmt.Sprintf(`apiVersion: v1
kind: Config
current-context: first
clusters:
  - name: first
    cluster: {server: %q, insecure-skip-tls-verify: true}
  - name: second
    cluster: {server: %q, insecure-skip-tls-verify: true}
users:
  - name: first
    user: {token: first-token}
  - name: second
    user: {token: second-token}
contexts:
  - name: first
    context: {cluster: first, user: first}
  - name: second
    context: {cluster: second, user: second}
`, newVersionServer(t, "v1.33.1", "first-token"), newVersionServer(t, "v1.34.2", "second-token"))
	return writeFile(t, contents)
}

func writeFile(t *testing.T, contents string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("failed to write kubeconfig: %v", err)
	}
	return path
}

func assertServerVersion(t *testing.T, cfg config.Config, want string) {
	t.Helper()

	client, err := kubernetes.NewClientFromConfig(cfg)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	got, err := client.ServerVersion(context.Background())
	if err != nil {
		t.Fatalf("expected authenticated request to succeed, got %v", err)
	}
	if got != want {
		t.Errorf("expected version %q, got %q", want, got)
	}
}

func TestNewClientFromConfigSelectsContext(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		context     string
		wantVersion string
	}{
		{"current context by default", "", "v1.33.1"},
		{"configured context", "second", "v1.34.2"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertServerVersion(t, config.Config{
				KubernetesMode:                  "kubeconfig",
				KubeconfigPath:                  writeKubeconfig(t),
				KubernetesContext:               tc.context,
				KubernetesRequestTimeoutSeconds: 10,
			}, tc.wantVersion)
		})
	}
}

// Not parallel: it changes the process environment.
func TestNewClientFromConfigUsesDefaultLoadingRules(t *testing.T) {
	t.Setenv("KUBECONFIG", writeKubeconfig(t))

	assertServerVersion(t, config.Config{
		KubernetesMode:                  "kubeconfig",
		KubernetesRequestTimeoutSeconds: 10,
	}, "v1.33.1")
}

func TestNewClientFromConfigRejectsInvalidSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		cfg  config.Config
	}{
		{"missing kubeconfig", config.Config{KubernetesMode: "kubeconfig", KubeconfigPath: filepath.Join(t.TempDir(), "missing")}},
		{"malformed kubeconfig", config.Config{KubernetesMode: "kubeconfig", KubeconfigPath: writeFile(t, "clusters: [")}},
		{"unknown context", config.Config{KubernetesMode: "kubeconfig", KubeconfigPath: writeKubeconfig(t), KubernetesContext: "unknown"}},
		{"unknown mode", config.Config{KubernetesMode: "unknown", KubeconfigPath: writeKubeconfig(t)}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tc.cfg.KubernetesRequestTimeoutSeconds = 10
			if client, err := kubernetes.NewClientFromConfig(tc.cfg); err == nil || client != nil {
				t.Errorf("expected an error and no client, got %v and %v", client, err)
			}
		})
	}
}

// Not parallel: it changes the process environment.
func TestNewClientFromConfigInClusterModeFailsOutsideCluster(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	t.Setenv("KUBERNETES_SERVICE_PORT", "")
	// A usable kubeconfig must not be used as a silent fallback.
	t.Setenv("KUBECONFIG", writeKubeconfig(t))

	_, err := kubernetes.NewClientFromConfig(config.Config{
		KubernetesMode:                  "incluster",
		KubernetesRequestTimeoutSeconds: 10,
	})
	if !errors.Is(err, rest.ErrNotInCluster) {
		t.Errorf("expected rest.ErrNotInCluster, got %v", err)
	}
}
