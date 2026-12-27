// Package resources implements Kubernetes resource discovery, normalisation, and health assessment.
package resources

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// NamespaceClient lists namespaces from the Kubernetes API. It is limited to listing so that
// NamespaceService cannot reach other resources or write operations.
type NamespaceClient interface {
	List(ctx context.Context, opts metav1.ListOptions) (*corev1.NamespaceList, error)
}

// NamespaceService retrieves and normalises Kubernetes namespaces from the API server.
type NamespaceService struct {
	client    NamespaceClient
	clusterID string
	timeout   time.Duration
}

// NewNamespaceService constructs a NamespaceService with the given client, cluster ID, and timeout.
func NewNamespaceService(client NamespaceClient, clusterID string, timeout time.Duration) *NamespaceService {
	return &NamespaceService{
		client:    client,
		clusterID: clusterID,
		timeout:   timeout,
	}
}

// ListNamespaces lists namespaces matching query.LabelSelector, sorts them stably by name,
// and returns the requested page wrapped in a models.ListResponse.
func (s *NamespaceService) ListNamespaces(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Namespace], error) {
	if s.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}

	opts := metav1.ListOptions{}
	if query.LabelSelector != nil && !query.LabelSelector.Empty() {
		opts.LabelSelector = query.LabelSelector.String()
	}

	list, err := s.client.List(ctx, opts)
	if err != nil {
		return models.ListResponse[models.Namespace]{}, fmt.Errorf("list namespaces: %w", err)
	}

	items := make([]models.Namespace, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, normaliseNamespace(&list.Items[i], s.clusterID))
	}

	slices.SortFunc(items, func(a, b models.Namespace) int {
		return strings.Compare(a.Name, b.Name)
	})

	return models.Paginate(items, query, s.clusterID), nil
}

func normaliseNamespace(ns *corev1.Namespace, clusterID string) models.Namespace {
	lbls := make(map[string]string, len(ns.Labels))
	maps.Copy(lbls, ns.Labels)

	var createdAt *string
	if !ns.CreationTimestamp.IsZero() {
		ts := ns.CreationTimestamp.UTC().Format(time.RFC3339)
		createdAt = &ts
	}

	return models.Namespace{
		ClusterID: clusterID,
		Name:      ns.Name,
		Status:    string(ns.Status.Phase),
		Labels:    lbls,
		CreatedAt: createdAt,
	}
}
