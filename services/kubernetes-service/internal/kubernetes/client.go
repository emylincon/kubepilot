// Package kubernetes manages Kubernetes client construction, health checks and error mapping.
package kubernetes

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/version"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/config"
)

// Client wraps a client-go clientset with bounded timeouts for Kubernetes API operations.
type Client struct {
	clientset      clientgo.Interface
	watchClientset clientgo.Interface
	timeout        time.Duration
}

// NewClient constructs a Client using the provided clientset and per-request timeout.
func NewClient(clientset clientgo.Interface, timeout time.Duration) *Client {
	return &Client{
		clientset:      clientset,
		watchClientset: clientset,
		timeout:        timeout,
	}
}

// Clientset returns the underlying client-go Interface with per-request timeouts applied.
func (c *Client) Clientset() clientgo.Interface {
	return c.clientset
}

// WatchClientset returns a client-go Interface without a per-request HTTP timeout,
// suitable for long-lived SharedInformerFactory list/watch streams.
func (c *Client) WatchClientset() clientgo.Interface {
	if c.watchClientset != nil {
		return c.watchClientset
	}
	return c.clientset
}

// NewClientFromConfig builds a client-go clientset according to cfg.KubernetesMode.
// It supports "kubeconfig" (explicit path or default loading rules, with optional context)
// and "incluster" (service account credentials only, with no fallback to kubeconfig).
func NewClientFromConfig(cfg config.Config) (*Client, error) {
	restCfg, err := buildRESTConfig(cfg)
	if err != nil {
		return nil, err
	}

	watchRestCfg := rest.CopyConfig(restCfg)
	watchRestCfg.Timeout = 0

	timeout := cfg.KubernetesRequestTimeout()
	if timeout > 0 {
		restCfg.Timeout = timeout
	}

	clientset, err := clientgo.NewForConfig(restCfg)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes clientset: %w", err)
	}

	watchClientset, err := clientgo.NewForConfig(watchRestCfg)
	if err != nil {
		return nil, fmt.Errorf("create kubernetes watch clientset: %w", err)
	}

	client := NewClient(clientset, timeout)
	client.watchClientset = watchClientset
	return client, nil
}

func buildRESTConfig(cfg config.Config) (*rest.Config, error) {
	switch cfg.KubernetesMode {
	case config.KubernetesModeInCluster:
		restCfg, err := rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("load in-cluster kubernetes config: %w", err)
		}
		return restCfg, nil

	case config.KubernetesModeKubeconfig:
		loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
		if cfg.KubeconfigPath != "" {
			loadingRules.ExplicitPath = cfg.KubeconfigPath
		}
		rawCfg, err := loadingRules.Load()
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig: %w", err)
		}
		overrides := &clientcmd.ConfigOverrides{}
		if cfg.KubernetesContext != "" {
			overrides.CurrentContext = cfg.KubernetesContext
		}
		// NewNonInteractiveClientConfig avoids the deferred loader's silent fallback to
		// in-cluster service account credentials when a kubeconfig is empty.
		clientCfg := clientcmd.NewNonInteractiveClientConfig(*rawCfg, cfg.KubernetesContext, overrides, loadingRules)
		restCfg, err := clientCfg.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig: %w", err)
		}
		return restCfg, nil

	default:
		return nil, fmt.Errorf("unsupported kubernetes mode %q", cfg.KubernetesMode)
	}
}

// ServerVersion retrieves the cluster's Kubernetes GitVersion within the client's timeout.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	info, err := c.fetchServerVersion(ctx)
	if err != nil {
		return "", fmt.Errorf("get kubernetes server version: %w", err)
	}
	return info.GitVersion, nil
}

// CheckHealth verifies that the Kubernetes API server is reachable and responds to /version.
func (c *Client) CheckHealth(ctx context.Context) error {
	if _, err := c.fetchServerVersion(ctx); err != nil {
		return fmt.Errorf("check kubernetes health: %w", err)
	}
	return nil
}

func (c *Client) fetchServerVersion(ctx context.Context) (*version.Info, error) {
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Discovery().RESTClient() is nil on fake.NewSimpleClientset(), so fall back to
	// Discovery().ServerVersion() when no REST client is available.
	restClient := c.clientset.Discovery().RESTClient()
	if restClient == nil {
		return c.clientset.Discovery().ServerVersion()
	}

	body, err := restClient.Get().AbsPath("/version").Do(ctx).Raw()
	if err != nil {
		return nil, err
	}

	var info version.Info
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("decode kubernetes server version: %w", err)
	}
	if info.GitVersion == "" {
		return nil, fmt.Errorf("kubernetes server version response missing gitVersion")
	}
	return &info, nil
}
