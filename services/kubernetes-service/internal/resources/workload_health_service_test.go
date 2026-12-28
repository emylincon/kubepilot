package resources_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

func newWorkloadHealthService(
	t *testing.T, pods []*corev1.Pod, deployments []*appsv1.Deployment,
) *resources.WorkloadHealthService {
	t.Helper()

	return resources.NewWorkloadHealthService(
		newPodLister(t, pods...), newDeploymentLister(t, deployments...), stubSyncer(true), testClusterID,
	)
}

func healthyPod(namespace, name string) *corev1.Pod {
	return newPod(namespace, name, corev1.PodRunning, runningContainer("app", true))
}

func degradedPod(namespace, name string) *corev1.Pod {
	return newPod(namespace, name, corev1.PodRunning, runningContainer("app", false))
}

func unhealthyPod(namespace, name string) *corev1.Pod {
	return newPod(namespace, name, corev1.PodRunning, waitingContainer("app", "CrashLoopBackOff"))
}

func TestGetWorkloadHealth_AggregatesCounts(t *testing.T) {
	t.Parallel()

	// Every count within a scope differs where possible, so a swapped field is detected.
	service := newWorkloadHealthService(t,
		[]*corev1.Pod{
			healthyPod("payments", "healthy-1"),
			healthyPod("payments", "healthy-2"),
			healthyPod("payments", "healthy-3"),
			healthyPod("payments", "healthy-4"),
			degradedPod("payments", "degraded-1"),
			degradedPod("payments", "degraded-2"),
			degradedPod("payments", "degraded-3"),
			unhealthyPod("payments", "unhealthy-1"),
			unhealthyPod("payments", "unhealthy-2"),
			newPod("payments", "unknown-1", corev1.PodUnknown),
			healthyPod("web", "healthy-1"),
			degradedPod("staging", "degraded-1"),
		},
		[]*appsv1.Deployment{
			newDeployment("payments", "healthy-1", 1, 1),
			newDeployment("payments", "healthy-2", 1, 1),
			newDeployment("payments", "scaled-to-zero", 0, 0),
			newDeployment("payments", "degraded-1", 2, 1),
			newDeployment("payments", "degraded-2", 2, 1),
			newDeployment("payments", "unhealthy-1", 2, 0),
			newDeployment("web", "healthy-1", 1, 1),
		},
	)

	tests := []struct {
		name            string
		namespace       string
		wantOverall     string
		wantPods        models.PodHealthCounts
		wantDeployments models.DeploymentHealthCounts
	}{
		{
			"cluster-wide", "", "unhealthy",
			models.PodHealthCounts{Total: 12, Healthy: 5, Degraded: 4, Unhealthy: 2, Unknown: 1},
			models.DeploymentHealthCounts{Total: 7, Healthy: 4, Degraded: 2, Unhealthy: 1},
		},
		{
			"mixed namespace", "payments", "unhealthy",
			models.PodHealthCounts{Total: 10, Healthy: 4, Degraded: 3, Unhealthy: 2, Unknown: 1},
			models.DeploymentHealthCounts{Total: 6, Healthy: 3, Degraded: 2, Unhealthy: 1},
		},
		{
			"healthy namespace", "web", "healthy",
			models.PodHealthCounts{Total: 1, Healthy: 1},
			models.DeploymentHealthCounts{Total: 1, Healthy: 1},
		},
		{
			"namespace without deployments", "staging", "degraded",
			models.PodHealthCounts{Total: 1, Degraded: 1},
			models.DeploymentHealthCounts{},
		},
		{"empty namespace", "missing", "healthy", models.PodHealthCounts{}, models.DeploymentHealthCounts{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := service.GetWorkloadHealth(t.Context(), tc.namespace)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			want := models.WorkloadHealthSummary{
				ClusterID:     testClusterID,
				Namespace:     tc.namespace,
				OverallHealth: tc.wantOverall,
				Pods:          tc.wantPods,
				Deployments:   tc.wantDeployments,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("expected %+v, got %+v", want, got)
			}
		})
	}
}

func TestGetWorkloadHealth_DerivesOverallHealth(t *testing.T) {
	t.Parallel()

	const namespace = "payments"
	tests := []struct {
		name        string
		pods        []*corev1.Pod
		deployments []*appsv1.Deployment
		want        string
	}{
		{"empty cluster", nil, nil, "healthy"},
		{
			"everything healthy",
			[]*corev1.Pod{healthyPod(namespace, "a")},
			[]*appsv1.Deployment{newDeployment(namespace, "a", 1, 1)},
			"healthy",
		},
		{
			"degraded pod only",
			[]*corev1.Pod{healthyPod(namespace, "a"), degradedPod(namespace, "b")},
			[]*appsv1.Deployment{newDeployment(namespace, "a", 1, 1)},
			"degraded",
		},
		{
			"degraded deployment only",
			[]*corev1.Pod{healthyPod(namespace, "a")},
			[]*appsv1.Deployment{newDeployment(namespace, "a", 2, 1)},
			"degraded",
		},
		{
			"unhealthy pod outranks degraded deployment",
			[]*corev1.Pod{unhealthyPod(namespace, "a")},
			[]*appsv1.Deployment{newDeployment(namespace, "a", 2, 1)},
			"unhealthy",
		},
		{
			"unhealthy deployment outranks degraded pod",
			[]*corev1.Pod{degradedPod(namespace, "a")},
			[]*appsv1.Deployment{newDeployment(namespace, "a", 2, 0)},
			"unhealthy",
		},
		{
			"unknown pod does not change overall health",
			[]*corev1.Pod{newPod(namespace, "a", corev1.PodUnknown)}, nil,
			"healthy",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := newWorkloadHealthService(t, tc.pods, tc.deployments).GetWorkloadHealth(t.Context(), "")
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got.OverallHealth != tc.want {
				t.Errorf("expected overall health %q, got %q", tc.want, got.OverallHealth)
			}
		})
	}
}

func TestGetWorkloadHealth_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	// Counts from a partially filled cache would understate failures.
	service := resources.NewWorkloadHealthService(
		newPodLister(t, healthyPod("payments", "partial")),
		newDeploymentLister(t),
		stubSyncer(false),
		testClusterID,
	)

	for _, namespace := range []string{"", "payments"} {
		if _, err := service.GetWorkloadHealth(t.Context(), namespace); !errors.Is(err, resources.ErrCacheNotSynced) {
			t.Errorf("expected ErrCacheNotSynced for namespace %q, got %v", namespace, err)
		}
	}
}

func TestGetWorkloadHealth_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	unavailable := apierrors.NewServiceUnavailable("unavailable")
	tests := []struct {
		name    string
		service *resources.WorkloadHealthService
	}{
		{"pods", resources.NewWorkloadHealthService(
			failingPodLister{err: unavailable}, newDeploymentLister(t), stubSyncer(true), testClusterID,
		)},
		{"deployments", resources.NewWorkloadHealthService(
			newPodLister(t), failingDeploymentLister{err: unavailable}, stubSyncer(true), testClusterID,
		)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			for _, namespace := range []string{"", "payments"} {
				_, err := tc.service.GetWorkloadHealth(t.Context(), namespace)
				if !apierrors.IsServiceUnavailable(err) {
					t.Errorf("expected the lister error to be preserved for namespace %q, got %v", namespace, err)
				}
			}
		})
	}
}

func TestGetWorkloadHealth_WithWatcherManager(t *testing.T) {
	t.Parallel()

	clientset := fake.NewClientset(healthyPod("payments", "api"), newDeployment("payments", "api", 2, 1))
	manager, err := watchers.NewManager(clientset, 0, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("failed to create watcher manager: %v", err)
	}
	service := resources.NewWorkloadHealthService(manager.Pods(), manager.Deployments(), manager, testClusterID)

	if _, err := service.GetWorkloadHealth(t.Context(), ""); !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Fatalf("expected ErrCacheNotSynced before manager starts, got %v", err)
	}

	watchCtx, cancelWatch := context.WithCancel(t.Context())
	manager.Start(watchCtx)
	t.Cleanup(func() {
		cancelWatch()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), testTimeout)
		defer cancelShutdown()
		if err := manager.Shutdown(shutdownCtx); err != nil {
			t.Errorf("failed to shut down watcher manager: %v", err)
		}
	})

	syncCtx, cancelSync := context.WithTimeout(t.Context(), testTimeout)
	defer cancelSync()
	if err := manager.WaitForCacheSync(syncCtx); err != nil {
		t.Fatalf("failed to sync watcher caches: %v", err)
	}

	got, err := service.GetWorkloadHealth(t.Context(), "")
	if err != nil {
		t.Fatalf("expected no error after cache sync, got %v", err)
	}
	if got.Pods.Healthy != 1 || got.Deployments.Degraded != 1 || got.OverallHealth != "degraded" {
		t.Errorf("expected 1 healthy pod, 1 degraded deployment and degraded overall, got %+v", got)
	}
}
