package resources

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	appsv1listers "k8s.io/client-go/listers/apps/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	deploymentHealthHealthy   = "healthy"
	deploymentHealthDegraded  = "degraded"
	deploymentHealthUnhealthy = "unhealthy"

	deploymentRevisionAnnotation = "deployment.kubernetes.io/revision"

	// maxReplicaSetsPerHistory bounds the upstream ReplicaSet list call for rollout history.
	maxReplicaSetsPerHistory int64 = 500
)

// ErrDeploymentNotFound is returned when a requested deployment does not exist in the informer cache.
var ErrDeploymentNotFound = errors.New("deployment not found")

// ReplicaSetClient lists ReplicaSets in a namespace from the Kubernetes API.
type ReplicaSetClient interface {
	List(ctx context.Context, namespace string, opts metav1.ListOptions) (*appsv1.ReplicaSetList, error)
}

// DeploymentService retrieves, normalises, and classifies Kubernetes deployments from the informer
// cache, and fetches rollout history from ReplicaSets.
type DeploymentService struct {
	lister      appsv1listers.DeploymentLister
	replicaSets ReplicaSetClient
	syncer      CacheSyncer
	clusterID   string
	timeout     time.Duration
}

// NewDeploymentService constructs a DeploymentService backed by lister, replicaSets, and syncer.
func NewDeploymentService(
	lister appsv1listers.DeploymentLister,
	replicaSets ReplicaSetClient,
	syncer CacheSyncer,
	clusterID string,
	timeout time.Duration,
) *DeploymentService {
	return &DeploymentService{
		lister:      lister,
		replicaSets: replicaSets,
		syncer:      syncer,
		clusterID:   clusterID,
		timeout:     timeout,
	}
}

// ListDeployments returns deployments from the informer cache matching query.Namespace,
// query.LabelSelector, and statusFilter (matched case-insensitively against health), sorted stably
// by (namespace, name) and paginated according to query.
// Returns ErrCacheNotSynced if the cache is not ready.
func (s *DeploymentService) ListDeployments(
	_ context.Context,
	query models.ListQuery,
	statusFilter string,
) (models.ListResponse[models.Deployment], error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.ListResponse[models.Deployment]{}, fmt.Errorf("list deployments: %w", ErrCacheNotSynced)
	}

	selector := query.LabelSelector
	if selector == nil {
		selector = labels.Everything()
	}

	var (
		deployments []*appsv1.Deployment
		err         error
	)
	if query.Namespace != "" {
		deployments, err = s.lister.Deployments(query.Namespace).List(selector)
	} else {
		deployments, err = s.lister.List(selector)
	}
	if err != nil {
		return models.ListResponse[models.Deployment]{}, fmt.Errorf("list deployments: %w", err)
	}

	items := make([]models.Deployment, 0, len(deployments))
	for _, deploy := range deployments {
		normalised := normaliseDeployment(deploy, s.clusterID)
		if statusFilter != "" && !strings.EqualFold(normalised.Health, statusFilter) {
			continue
		}
		items = append(items, normalised)
	}

	slices.SortFunc(items, func(a, b models.Deployment) int {
		if c := strings.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})

	return models.Paginate(items, query, s.clusterID), nil
}

// GetDeployment returns a single normalised deployment from the informer cache.
// Returns ErrCacheNotSynced if the cache is not ready, or ErrDeploymentNotFound if missing.
func (s *DeploymentService) GetDeployment(_ context.Context, namespace, name string) (models.Deployment, error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.Deployment{}, fmt.Errorf("get deployment: %w", ErrCacheNotSynced)
	}

	deploy, err := s.lister.Deployments(namespace).Get(name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return models.Deployment{}, fmt.Errorf("get deployment %s/%s: %w", namespace, name, ErrDeploymentNotFound)
		}
		return models.Deployment{}, fmt.Errorf("get deployment %s/%s: %w", namespace, name, err)
	}

	return normaliseDeployment(deploy, s.clusterID), nil
}

// GetDeploymentHistory returns the ReplicaSet rollout history for a deployment, sorted by revision
// descending. Returns ErrCacheNotSynced if the cache is not ready, or ErrDeploymentNotFound if the
// deployment does not exist.
func (s *DeploymentService) GetDeploymentHistory(
	ctx context.Context,
	namespace, name string,
) (models.DeploymentHistory, error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.DeploymentHistory{}, fmt.Errorf("get deployment history: %w", ErrCacheNotSynced)
	}

	deploy, err := s.lister.Deployments(namespace).Get(name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return models.DeploymentHistory{}, fmt.Errorf("get deployment history %s/%s: %w", namespace, name, ErrDeploymentNotFound)
		}
		return models.DeploymentHistory{}, fmt.Errorf("get deployment history %s/%s: %w", namespace, name, err)
	}

	if s.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}

	opts := metav1.ListOptions{Limit: maxReplicaSetsPerHistory}
	if deploy.Spec.Selector != nil {
		selector, selErr := metav1.LabelSelectorAsSelector(deploy.Spec.Selector)
		if selErr != nil {
			return models.DeploymentHistory{}, fmt.Errorf("parse deployment selector for %s/%s: %w", namespace, name, selErr)
		}
		opts.LabelSelector = selector.String()
	}

	rsList, err := s.replicaSets.List(ctx, namespace, opts)
	if err != nil {
		return models.DeploymentHistory{}, fmt.Errorf("list replica sets for %s/%s: %w", namespace, name, err)
	}

	currentRevision := parseRevision(deploy.Annotations)
	revisions := make([]models.DeploymentRevision, 0)
	for i := range rsList.Items {
		rs := &rsList.Items[i]
		if !isOwnedByDeployment(rs, deploy) {
			continue
		}
		rev := parseRevision(rs.Annotations)
		images := extractContainerImages(rs.Spec.Template.Spec.Containers)

		var createdAt *string
		if !rs.CreationTimestamp.IsZero() {
			ts := rs.CreationTimestamp.UTC().Format(time.RFC3339)
			createdAt = &ts
		}

		revisions = append(revisions, models.DeploymentRevision{
			Revision:          rev,
			ReplicaSet:        rs.Name,
			Images:            images,
			Replicas:          rs.Status.Replicas,
			ReadyReplicas:     rs.Status.ReadyReplicas,
			AvailableReplicas: rs.Status.AvailableReplicas,
			IsCurrent:         currentRevision > 0 && rev == currentRevision,
			CreatedAt:         createdAt,
		})
	}

	slices.SortFunc(revisions, func(a, b models.DeploymentRevision) int {
		if c := cmp.Compare(b.Revision, a.Revision); c != 0 {
			return c
		}
		return strings.Compare(a.ReplicaSet, b.ReplicaSet)
	})

	return models.DeploymentHistory{
		ClusterID:       s.clusterID,
		Deployment:      deploy.Name,
		Namespace:       deploy.Namespace,
		CurrentRevision: currentRevision,
		Revisions:       revisions,
	}, nil
}

func normaliseDeployment(deploy *appsv1.Deployment, clusterID string) models.Deployment {
	desired := desiredReplicas(deploy)
	images := extractContainerImages(deploy.Spec.Template.Spec.Containers)
	conditions := normaliseDeploymentConditions(deploy.Status.Conditions)

	lbls := make(map[string]string, len(deploy.Labels))
	maps.Copy(lbls, deploy.Labels)

	var createdAt *string
	if !deploy.CreationTimestamp.IsZero() {
		ts := deploy.CreationTimestamp.UTC().Format(time.RFC3339)
		createdAt = &ts
	}

	return models.Deployment{
		ClusterID:           clusterID,
		Name:                deploy.Name,
		Namespace:           deploy.Namespace,
		Replicas:            desired,
		ReadyReplicas:       deploy.Status.ReadyReplicas,
		AvailableReplicas:   deploy.Status.AvailableReplicas,
		UpdatedReplicas:     deploy.Status.UpdatedReplicas,
		UnavailableReplicas: deploy.Status.UnavailableReplicas,
		Health:              classifyDeploymentHealth(deploy),
		Strategy:            string(deploy.Spec.Strategy.Type),
		Images:              images,
		Conditions:          conditions,
		Labels:              lbls,
		CreatedAt:           createdAt,
	}
}

func desiredReplicas(deploy *appsv1.Deployment) int32 {
	if deploy.Spec.Replicas == nil {
		return 1
	}
	return *deploy.Spec.Replicas
}

func classifyDeploymentHealth(deploy *appsv1.Deployment) string {
	desired := desiredReplicas(deploy)

	var (
		hasReplicaFailure bool
		progressingFalse  bool
		availableFalse    bool
	)
	for _, c := range deploy.Status.Conditions {
		switch c.Type {
		case appsv1.DeploymentReplicaFailure:
			if c.Status == corev1.ConditionTrue {
				hasReplicaFailure = true
			}
		case appsv1.DeploymentProgressing:
			if c.Status == corev1.ConditionFalse {
				progressingFalse = true
			}
		case appsv1.DeploymentAvailable:
			if c.Status == corev1.ConditionFalse {
				availableFalse = true
			}
		}
	}

	if hasReplicaFailure || progressingFalse {
		return deploymentHealthUnhealthy
	}
	if desired == 0 {
		return deploymentHealthHealthy
	}
	if deploy.Status.AvailableReplicas == 0 {
		return deploymentHealthUnhealthy
	}
	if deploy.Status.AvailableReplicas < desired ||
		deploy.Status.ReadyReplicas < desired ||
		deploy.Status.UpdatedReplicas < desired ||
		deploy.Status.UnavailableReplicas > 0 ||
		availableFalse {
		return deploymentHealthDegraded
	}
	return deploymentHealthHealthy
}

func normaliseDeploymentConditions(conditions []appsv1.DeploymentCondition) []models.DeploymentCondition {
	result := make([]models.DeploymentCondition, 0, len(conditions))
	for _, c := range conditions {
		var lastTransition *string
		if !c.LastTransitionTime.IsZero() {
			ts := c.LastTransitionTime.UTC().Format(time.RFC3339)
			lastTransition = &ts
		}
		result = append(result, models.DeploymentCondition{
			Type:               string(c.Type),
			Status:             string(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: lastTransition,
		})
	}
	return result
}

func extractContainerImages(containers []corev1.Container) []string {
	images := make([]string, 0, len(containers))
	for _, c := range containers {
		if c.Image != "" {
			images = append(images, c.Image)
		}
	}
	return images
}

func isOwnedByDeployment(rs *appsv1.ReplicaSet, deploy *appsv1.Deployment) bool {
	for _, ref := range rs.OwnerReferences {
		if ref.Kind != "Deployment" {
			continue
		}
		if deploy.UID != "" {
			if ref.UID == deploy.UID {
				return true
			}
			continue
		}
		if ref.Name == deploy.Name {
			return true
		}
	}
	return false
}

func parseRevision(annotations map[string]string) int64 {
	raw, ok := annotations[deploymentRevisionAnnotation]
	if !ok {
		return 0
	}
	rev, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || rev < 0 {
		return 0
	}
	return rev
}
