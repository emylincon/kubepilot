// Package watchers manages Kubernetes SharedInformerFactory caches for Pods, Deployments,
// Nodes, and Events.
package watchers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"k8s.io/client-go/informers"
	clientgo "k8s.io/client-go/kubernetes"
	appsv1listers "k8s.io/client-go/listers/apps/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/kubernetes"
)

// Manager owns the shared informer factory and exposes typed read-only listers for
// Pods, Deployments, Nodes, and Events.
type Manager struct {
	factory informers.SharedInformerFactory
	logger  *slog.Logger

	podInformer        cache.SharedIndexInformer
	deploymentInformer cache.SharedIndexInformer
	nodeInformer       cache.SharedIndexInformer
	eventInformer      cache.SharedIndexInformer

	podLister        corev1listers.PodLister
	deploymentLister appsv1listers.DeploymentLister
	nodeLister       corev1listers.NodeLister
	eventLister      corev1listers.EventLister

	startOnce sync.Once
	started   atomic.Bool
}

// NewManager constructs a Manager with informers for Pods, Deployments, Nodes, and Events.
// A resyncPeriod of 0 disables periodic resyncs.
func NewManager(clientset clientgo.Interface, resyncPeriod time.Duration, logger *slog.Logger) (*Manager, error) {
	if clientset == nil {
		return nil, errors.New("kubernetes clientset is required")
	}
	if resyncPeriod < 0 {
		return nil, fmt.Errorf("informer resync period must not be negative, got %s", resyncPeriod)
	}
	if logger == nil {
		logger = slog.Default()
	}

	factory := informers.NewSharedInformerFactory(clientset, resyncPeriod)

	pods := factory.Core().V1().Pods()
	deployments := factory.Apps().V1().Deployments()
	nodes := factory.Core().V1().Nodes()
	events := factory.Core().V1().Events()

	m := &Manager{
		factory:            factory,
		logger:             logger,
		podInformer:        pods.Informer(),
		deploymentInformer: deployments.Informer(),
		nodeInformer:       nodes.Informer(),
		eventInformer:      events.Informer(),
		podLister:          pods.Lister(),
		deploymentLister:   deployments.Lister(),
		nodeLister:         nodes.Lister(),
		eventLister:        events.Lister(),
	}

	registered := []struct {
		resource string
		informer cache.SharedIndexInformer
	}{
		{resource: "pods", informer: m.podInformer},
		{resource: "deployments", informer: m.deploymentInformer},
		{resource: "nodes", informer: m.nodeInformer},
		{resource: "events", informer: m.eventInformer},
	}
	for _, entry := range registered {
		resource := entry.resource
		if err := entry.informer.SetWatchErrorHandler(func(_ *cache.Reflector, err error) {
			_, code, _ := kubernetes.MapError(err)
			m.logger.Warn(
				"kubernetes informer watch error",
				slog.String("resource", resource),
				slog.String("error_code", code),
				slog.String("reason", kubernetes.ErrorReason(err)),
			)
		}); err != nil {
			return nil, fmt.Errorf("register watch error handler for %s: %w", resource, err)
		}
	}

	return m, nil
}

// Start begins running all registered informers until ctx is cancelled.
// Calling Start more than once is a no-op.
func (m *Manager) Start(ctx context.Context) {
	m.startOnce.Do(func() {
		m.started.Store(true)
		m.factory.Start(ctx.Done())
	})
}

// WaitForCacheSync blocks until all four informer caches have completed their initial sync,
// or until ctx is cancelled or expires.
func (m *Manager) WaitForCacheSync(ctx context.Context) error {
	if !m.started.Load() {
		return errors.New("informer manager has not been started")
	}

	synced := cache.WaitForCacheSync(
		ctx.Done(),
		m.podInformer.HasSynced,
		m.deploymentInformer.HasSynced,
		m.nodeInformer.HasSynced,
		m.eventInformer.HasSynced,
	)
	if !synced {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("wait for informer cache sync: %w", err)
		}
		return errors.New("wait for informer cache sync: caches did not sync")
	}
	return nil
}

// HasSynced reports whether all four informer caches have completed their initial sync.
func (m *Manager) HasSynced() bool {
	if !m.started.Load() {
		return false
	}
	return m.podInformer.HasSynced() &&
		m.deploymentInformer.HasSynced() &&
		m.nodeInformer.HasSynced() &&
		m.eventInformer.HasSynced()
}

// Shutdown waits for all started informer goroutines to exit, bounded by ctx.
// Callers must cancel the context passed to Start before calling Shutdown.
func (m *Manager) Shutdown(ctx context.Context) error {
	if !m.started.Load() {
		return nil
	}
	done := make(chan struct{})
	go func() {
		m.factory.Shutdown()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for informers to stop: %w", ctx.Err())
	}
}

// Pods returns the cached Pod lister.
func (m *Manager) Pods() corev1listers.PodLister {
	return m.podLister
}

// Deployments returns the cached Deployment lister.
func (m *Manager) Deployments() appsv1listers.DeploymentLister {
	return m.deploymentLister
}

// Nodes returns the cached Node lister.
func (m *Manager) Nodes() corev1listers.NodeLister {
	return m.nodeLister
}

// Events returns the cached Event lister.
func (m *Manager) Events() corev1listers.EventLister {
	return m.eventLister
}
