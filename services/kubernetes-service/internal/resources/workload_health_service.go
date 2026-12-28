package resources

import (
	"context"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	appsv1listers "k8s.io/client-go/listers/apps/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// WorkloadHealthService aggregates Pod and Deployment health counts from informer caches.
type WorkloadHealthService struct {
	pods        corev1listers.PodLister
	deployments appsv1listers.DeploymentLister
	syncer      CacheSyncer
	clusterID   string
}

// NewWorkloadHealthService constructs a WorkloadHealthService backed by pod and deployment listers.
func NewWorkloadHealthService(
	pods corev1listers.PodLister,
	deployments appsv1listers.DeploymentLister,
	syncer CacheSyncer,
	clusterID string,
) *WorkloadHealthService {
	return &WorkloadHealthService{
		pods:        pods,
		deployments: deployments,
		syncer:      syncer,
		clusterID:   clusterID,
	}
}

// GetWorkloadHealth returns aggregated Pod and Deployment health counts across the cluster,
// or scoped to namespace when non-empty. Returns ErrCacheNotSynced if the cache is not ready.
func (s *WorkloadHealthService) GetWorkloadHealth(
	_ context.Context,
	namespace string,
) (models.WorkloadHealthSummary, error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.WorkloadHealthSummary{}, fmt.Errorf("get workload health: %w", ErrCacheNotSynced)
	}

	var (
		pods []*corev1.Pod
		err  error
	)
	if namespace != "" {
		pods, err = s.pods.Pods(namespace).List(labels.Everything())
	} else {
		pods, err = s.pods.List(labels.Everything())
	}
	if err != nil {
		return models.WorkloadHealthSummary{}, fmt.Errorf("list pods for workload health: %w", err)
	}

	var deployments []*appsv1.Deployment
	if namespace != "" {
		deployments, err = s.deployments.Deployments(namespace).List(labels.Everything())
	} else {
		deployments, err = s.deployments.List(labels.Everything())
	}
	if err != nil {
		return models.WorkloadHealthSummary{}, fmt.Errorf("list deployments for workload health: %w", err)
	}

	var podCounts models.PodHealthCounts
	for _, pod := range pods {
		podCounts.Total++
		health, _ := classifyPodHealth(pod)
		switch health {
		case podHealthHealthy:
			podCounts.Healthy++
		case podHealthDegraded:
			podCounts.Degraded++
		case podHealthUnhealthy:
			podCounts.Unhealthy++
		default:
			podCounts.Unknown++
		}
	}

	var deployCounts models.DeploymentHealthCounts
	for _, deploy := range deployments {
		deployCounts.Total++
		switch classifyDeploymentHealth(deploy) {
		case deploymentHealthHealthy:
			deployCounts.Healthy++
		case deploymentHealthDegraded:
			deployCounts.Degraded++
		case deploymentHealthUnhealthy:
			deployCounts.Unhealthy++
		}
	}

	overall := deploymentHealthHealthy
	switch {
	case podCounts.Unhealthy > 0 || deployCounts.Unhealthy > 0:
		overall = deploymentHealthUnhealthy
	case podCounts.Degraded > 0 || deployCounts.Degraded > 0:
		overall = deploymentHealthDegraded
	}

	return models.WorkloadHealthSummary{
		ClusterID:     s.clusterID,
		Namespace:     namespace,
		OverallHealth: overall,
		Pods:          podCounts,
		Deployments:   deployCounts,
	}, nil
}
