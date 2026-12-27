package resources

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	corev1listers "k8s.io/client-go/listers/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	nodeRoleLabelPrefix = "node-role.kubernetes.io/"
	legacyNodeRoleLabel = "kubernetes.io/role"

	nodeHealthHealthy   = "healthy"
	nodeHealthDegraded  = "degraded"
	nodeHealthUnhealthy = "unhealthy"
	nodeHealthUnknown   = "unknown"

	nodeStatusReady    = "Ready"
	nodeStatusNotReady = "NotReady"
	nodeStatusUnknown  = "Unknown"
)

// ErrCacheNotSynced is returned when a cache-backed query is attempted before the informer
// cache has completed its initial sync.
var ErrCacheNotSynced = errors.New("informer cache has not synced")

// CacheSyncer reports whether an informer cache has completed its initial sync.
type CacheSyncer interface {
	HasSynced() bool
}

// NodeService retrieves and normalises Kubernetes nodes from the informer cache.
type NodeService struct {
	lister    corev1listers.NodeLister
	syncer    CacheSyncer
	clusterID string
}

// NewNodeService constructs a NodeService backed by lister and syncer.
func NewNodeService(lister corev1listers.NodeLister, syncer CacheSyncer, clusterID string) *NodeService {
	return &NodeService{
		lister:    lister,
		syncer:    syncer,
		clusterID: clusterID,
	}
}

// ListNodes returns nodes from the informer cache matching query.LabelSelector, sorted stably
// by name and paginated according to query. Returns ErrCacheNotSynced if the cache is not ready.
func (s *NodeService) ListNodes(_ context.Context, query models.ListQuery) (models.ListResponse[models.Node], error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.ListResponse[models.Node]{}, fmt.Errorf("list nodes: %w", ErrCacheNotSynced)
	}

	selector := query.LabelSelector
	if selector == nil {
		selector = labels.Everything()
	}

	nodes, err := s.lister.List(selector)
	if err != nil {
		return models.ListResponse[models.Node]{}, fmt.Errorf("list nodes: %w", err)
	}

	items := make([]models.Node, 0, len(nodes))
	for _, node := range nodes {
		items = append(items, normaliseNode(node, s.clusterID))
	}

	slices.SortFunc(items, func(a, b models.Node) int {
		return strings.Compare(a.Name, b.Name)
	})

	return models.Paginate(items, query, s.clusterID), nil
}

func normaliseNode(node *corev1.Node, clusterID string) models.Node {
	health, status := assessNodeHealth(node)

	lbls := make(map[string]string, len(node.Labels))
	maps.Copy(lbls, node.Labels)

	conditions := make([]models.NodeCondition, 0, len(node.Status.Conditions))
	for _, c := range node.Status.Conditions {
		var transitionTime *string
		if !c.LastTransitionTime.IsZero() {
			ts := c.LastTransitionTime.UTC().Format(time.RFC3339)
			transitionTime = &ts
		}
		conditions = append(conditions, models.NodeCondition{
			Type:               string(c.Type),
			Status:             string(c.Status),
			Reason:             c.Reason,
			Message:            c.Message,
			LastTransitionTime: transitionTime,
		})
	}

	var createdAt *string
	if !node.CreationTimestamp.IsZero() {
		ts := node.CreationTimestamp.UTC().Format(time.RFC3339)
		createdAt = &ts
	}

	return models.Node{
		ClusterID:      clusterID,
		Name:           node.Name,
		Health:         health,
		Status:         status,
		Schedulable:    !node.Spec.Unschedulable,
		Roles:          extractNodeRoles(node.Labels),
		KubeletVersion: node.Status.NodeInfo.KubeletVersion,
		Conditions:     conditions,
		Capacity:       extractNodeResources(node.Status.Capacity),
		Allocatable:    extractNodeResources(node.Status.Allocatable),
		Labels:         lbls,
		CreatedAt:      createdAt,
	}
}

func assessNodeHealth(node *corev1.Node) (health, status string) {
	var readyStatus corev1.ConditionStatus
	hasPressure := false

	for _, c := range node.Status.Conditions {
		switch c.Type {
		case corev1.NodeReady:
			readyStatus = c.Status
		case corev1.NodeMemoryPressure, corev1.NodeDiskPressure, corev1.NodePIDPressure, corev1.NodeNetworkUnavailable:
			if c.Status == corev1.ConditionTrue {
				hasPressure = true
			}
		}
	}

	switch readyStatus {
	case corev1.ConditionTrue:
		if hasPressure || node.Spec.Unschedulable {
			return nodeHealthDegraded, nodeStatusReady
		}
		return nodeHealthHealthy, nodeStatusReady
	case corev1.ConditionFalse:
		return nodeHealthUnhealthy, nodeStatusNotReady
	default:
		return nodeHealthUnknown, nodeStatusUnknown
	}
}

func extractNodeRoles(nodeLabels map[string]string) []string {
	roleSet := make(map[string]struct{})
	for k, v := range nodeLabels {
		if role, ok := strings.CutPrefix(k, nodeRoleLabelPrefix); ok && role != "" {
			roleSet[role] = struct{}{}
		} else if k == legacyNodeRoleLabel && v != "" {
			roleSet[v] = struct{}{}
		}
	}

	roles := make([]string, 0, len(roleSet))
	for role := range roleSet {
		roles = append(roles, role)
	}
	slices.Sort(roles)
	return roles
}

func extractNodeResources(list corev1.ResourceList) models.NodeResources {
	return models.NodeResources{
		CPU:              resourceQuantityString(list, corev1.ResourceCPU),
		Memory:           resourceQuantityString(list, corev1.ResourceMemory),
		Pods:             resourceQuantityString(list, corev1.ResourcePods),
		EphemeralStorage: resourceQuantityString(list, corev1.ResourceEphemeralStorage),
	}
}

func resourceQuantityString(list corev1.ResourceList, name corev1.ResourceName) string {
	qty, ok := list[name]
	if !ok {
		return ""
	}
	return qty.String()
}
