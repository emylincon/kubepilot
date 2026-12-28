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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

type (
	coreEndpoints       = corev1.Endpoints       //nolint:staticcheck // core/v1 Endpoints backs GET /api/v1/services/{namespace}/{name}/endpoints in Phase 1.
	coreEndpointAddress = corev1.EndpointAddress //nolint:staticcheck // core/v1 Endpoints backs GET /api/v1/services/{namespace}/{name}/endpoints in Phase 1.
	coreEndpointPort    = corev1.EndpointPort    //nolint:staticcheck // core/v1 Endpoints backs GET /api/v1/services/{namespace}/{name}/endpoints in Phase 1.
)

// ErrEndpointsNotFound is returned when a requested Service's Endpoints resource does not exist.
var ErrEndpointsNotFound = errors.New("endpoints not found")

// ServiceClient lists Kubernetes Services from the API server.
type ServiceClient interface {
	List(ctx context.Context, namespace string, opts metav1.ListOptions) (*corev1.ServiceList, error)
}

// EndpointsClient fetches a Kubernetes Endpoints resource from the API server.
type EndpointsClient interface {
	Get(ctx context.Context, namespace, name string, opts metav1.GetOptions) (*coreEndpoints, error)
}

// ServiceService retrieves and normalises Kubernetes Services and their Endpoints.
type ServiceService struct {
	services  ServiceClient
	endpoints EndpointsClient
	clusterID string
	timeout   time.Duration
}

// NewServiceService constructs a ServiceService with the given clients, cluster ID, and timeout.
func NewServiceService(
	services ServiceClient,
	endpoints EndpointsClient,
	clusterID string,
	timeout time.Duration,
) *ServiceService {
	return &ServiceService{
		services:  services,
		endpoints: endpoints,
		clusterID: clusterID,
		timeout:   timeout,
	}
}

// ListServices lists services matching query.Namespace and query.LabelSelector, sorts them stably
// by (namespace, name), and returns the requested page wrapped in a models.ListResponse.
func (s *ServiceService) ListServices(
	ctx context.Context,
	query models.ListQuery,
) (models.ListResponse[models.Service], error) {
	if s.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}

	opts := metav1.ListOptions{}
	if query.LabelSelector != nil && !query.LabelSelector.Empty() {
		opts.LabelSelector = query.LabelSelector.String()
	}

	namespace := query.Namespace
	if namespace == "" {
		namespace = metav1.NamespaceAll
	}

	list, err := s.services.List(ctx, namespace, opts)
	if err != nil {
		return models.ListResponse[models.Service]{}, fmt.Errorf("list services: %w", err)
	}

	items := make([]models.Service, 0, len(list.Items))
	for i := range list.Items {
		items = append(items, normaliseService(&list.Items[i], s.clusterID))
	}

	slices.SortFunc(items, func(a, b models.Service) int {
		if c := strings.Compare(a.Namespace, b.Namespace); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})

	return models.Paginate(items, query, s.clusterID), nil
}

// GetServiceEndpoints fetches and normalises the Endpoints resource for a Service.
// Returns ErrEndpointsNotFound if the Endpoints resource does not exist.
func (s *ServiceService) GetServiceEndpoints(
	ctx context.Context,
	namespace, name string,
) (models.ServiceEndpoints, error) {
	if s.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}

	ep, err := s.endpoints.Get(ctx, namespace, name, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return models.ServiceEndpoints{}, fmt.Errorf("get endpoints %s/%s: %w", namespace, name, ErrEndpointsNotFound)
		}
		return models.ServiceEndpoints{}, fmt.Errorf("get endpoints %s/%s: %w", namespace, name, err)
	}

	return normaliseEndpoints(ep, s.clusterID), nil
}

func normaliseService(svc *corev1.Service, clusterID string) models.Service {
	externalIPs := make([]string, len(svc.Spec.ExternalIPs))
	copy(externalIPs, svc.Spec.ExternalIPs)

	ports := make([]models.ServicePort, 0, len(svc.Spec.Ports))
	for _, p := range svc.Spec.Ports {
		protocol := string(p.Protocol)
		if protocol == "" {
			protocol = string(corev1.ProtocolTCP)
		}
		ports = append(ports, models.ServicePort{
			Name:       p.Name,
			Protocol:   protocol,
			Port:       p.Port,
			TargetPort: p.TargetPort.String(),
			NodePort:   p.NodePort,
		})
	}

	selector := make(map[string]string, len(svc.Spec.Selector))
	maps.Copy(selector, svc.Spec.Selector)

	lbls := make(map[string]string, len(svc.Labels))
	maps.Copy(lbls, svc.Labels)

	var createdAt *string
	if !svc.CreationTimestamp.IsZero() {
		ts := svc.CreationTimestamp.UTC().Format(time.RFC3339)
		createdAt = &ts
	}

	return models.Service{
		ClusterID:   clusterID,
		Name:        svc.Name,
		Namespace:   svc.Namespace,
		Type:        string(svc.Spec.Type),
		ClusterIP:   svc.Spec.ClusterIP,
		ExternalIPs: externalIPs,
		Ports:       ports,
		Selector:    selector,
		Labels:      lbls,
		CreatedAt:   createdAt,
	}
}

func normaliseEndpoints(ep *coreEndpoints, clusterID string) models.ServiceEndpoints {
	subsets := make([]models.EndpointSubset, 0, len(ep.Subsets))
	readyTotal := 0
	notReadyTotal := 0

	for _, sub := range ep.Subsets {
		addresses := normaliseEndpointAddresses(sub.Addresses)
		notReady := normaliseEndpointAddresses(sub.NotReadyAddresses)
		ports := normaliseEndpointPorts(sub.Ports)

		readyTotal += len(addresses)
		notReadyTotal += len(notReady)

		subsets = append(subsets, models.EndpointSubset{
			Addresses:         addresses,
			NotReadyAddresses: notReady,
			Ports:             ports,
		})
	}

	return models.ServiceEndpoints{
		ClusterID:         clusterID,
		ServiceName:       ep.Name,
		Namespace:         ep.Namespace,
		ReadyAddresses:    readyTotal,
		NotReadyAddresses: notReadyTotal,
		Subsets:           subsets,
	}
}

func normaliseEndpointAddresses(addrs []coreEndpointAddress) []models.EndpointAddress {
	result := make([]models.EndpointAddress, 0, len(addrs))
	for _, a := range addrs {
		var nodeName string
		if a.NodeName != nil {
			nodeName = *a.NodeName
		}
		result = append(result, models.EndpointAddress{
			IP:       a.IP,
			NodeName: nodeName,
		})
	}
	return result
}

func normaliseEndpointPorts(ports []coreEndpointPort) []models.EndpointPort {
	result := make([]models.EndpointPort, 0, len(ports))
	for _, p := range ports {
		protocol := string(p.Protocol)
		if protocol == "" {
			protocol = string(corev1.ProtocolTCP)
		}
		result = append(result, models.EndpointPort{
			Name:     p.Name,
			Port:     p.Port,
			Protocol: protocol,
		})
	}
	return result
}
