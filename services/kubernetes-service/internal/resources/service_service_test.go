package resources_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

type (
	coreEndpoints      = corev1.Endpoints      //nolint:staticcheck // The agreed EndpointsClient reads core/v1 Endpoints.
	coreEndpointSubset = corev1.EndpointSubset //nolint:staticcheck // The agreed EndpointsClient reads core/v1 Endpoints.
)

// serviceClient adapts a clientset to resources.ServiceClient.
type serviceClient struct {
	clientset clientgo.Interface
}

func (c serviceClient) List(
	ctx context.Context, namespace string, opts metav1.ListOptions,
) (*corev1.ServiceList, error) {
	return c.clientset.CoreV1().Services(namespace).List(ctx, opts)
}

// endpointsClient adapts a clientset to resources.EndpointsClient.
type endpointsClient struct {
	clientset clientgo.Interface
}

func (c endpointsClient) Get(
	ctx context.Context, namespace, name string, opts metav1.GetOptions,
) (*coreEndpoints, error) {
	return c.clientset.CoreV1().Endpoints(namespace).Get(ctx, name, opts)
}

func newServiceService(clientset clientgo.Interface, timeout time.Duration) *resources.ServiceService {
	return resources.NewServiceService(
		serviceClient{clientset}, endpointsClient{clientset}, testClusterID, timeout,
	)
}

func newService(namespace, name string, serviceLabels map[string]string) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: serviceLabels},
		Spec:       corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP},
	}
}

func newEndpoints(namespace, name string, subsets ...coreEndpointSubset) *coreEndpoints {
	return &coreEndpoints{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Subsets:    subsets,
	}
}

func serviceKey(service models.Service) string { return service.Namespace + "/" + service.Name }

// newFailingClientset returns err for every request.
func newFailingClientset(err error) clientgo.Interface {
	clientset := fake.NewClientset()
	clientset.PrependReactor("*", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, err
	})
	return clientset
}

func TestListServices_EmptyClusterReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	resp, err := newServiceService(fake.NewClientset(), testTimeout).ListServices(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Service]{
		Items:     []models.Service{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListServices_NormalisesServices(t *testing.T) {
	t.Parallel()

	service := newService("payments", "api", map[string]string{"team": "payments"})
	service.CreationTimestamp = createdAt
	service.Spec = corev1.ServiceSpec{
		Type:        corev1.ServiceTypeNodePort,
		ClusterIP:   "10.96.0.10",
		ExternalIPs: []string{"203.0.113.5"},
		Selector:    map[string]string{"app": "api"},
		Ports: []corev1.ServicePort{
			{Name: "http", Protocol: corev1.ProtocolTCP, Port: 80, TargetPort: intstr.FromInt32(8080), NodePort: 30080},
			{Name: "metrics", Protocol: corev1.ProtocolTCP, Port: 9090, TargetPort: intstr.FromString("metrics")},
		},
	}
	bare := newService("web", "bare", nil)
	bare.Spec.ClusterIP = corev1.ClusterIPNone

	resp, err := newServiceService(fake.NewClientset(service, bare), testTimeout).
		ListServices(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	timestamp := createdAtUTC
	want := []models.Service{
		{
			ClusterID:   testClusterID,
			Name:        "api",
			Namespace:   "payments",
			Type:        "NodePort",
			ClusterIP:   "10.96.0.10",
			ExternalIPs: []string{"203.0.113.5"},
			Ports: []models.ServicePort{
				{Name: "http", Protocol: "TCP", Port: 80, TargetPort: "8080", NodePort: 30080},
				{Name: "metrics", Protocol: "TCP", Port: 9090, TargetPort: "metrics"},
			},
			Selector:  map[string]string{"app": "api"},
			Labels:    map[string]string{"team": "payments"},
			CreatedAt: &timestamp,
		},
		// Absent collections are empty rather than nil, so they serialise as [] and {}.
		{
			ClusterID:   testClusterID,
			Name:        "bare",
			Namespace:   "web",
			Type:        "ClusterIP",
			ClusterIP:   "None",
			ExternalIPs: []string{},
			Ports:       []models.ServicePort{},
			Selector:    map[string]string{},
			Labels:      map[string]string{},
		},
	}
	if !reflect.DeepEqual(resp.Items, want) {
		t.Errorf("expected items %#v, got %#v", want, resp.Items)
	}
}

func TestListServices_FiltersAndPaginatesInNamespaceNameOrder(t *testing.T) {
	t.Parallel()

	api := map[string]string{"app": "api"}
	service := newServiceService(fake.NewClientset(
		newService("web", "a", api),
		newService("payments", "c", nil),
		newService("payments", "b", api),
		newService("web", "d", nil),
		newService("payments", "a", api),
	), testTimeout)

	tests := []struct {
		name      string
		namespace string
		selector  string
		want      [][]string
	}{
		{"all services", "", "", [][]string{{"payments/a", "payments/b"}, {"payments/c", "web/a"}, {"web/d"}}},
		{"namespace", "payments", "", [][]string{{"payments/a", "payments/b"}, {"payments/c"}}},
		{"empty namespace", "missing", "", [][]string{{}}},
		{"label selector", "", "app=api", [][]string{{"payments/a", "payments/b"}, {"web/a"}}},
		{"label selector without match", "", "app=missing", [][]string{{}}},
		{"combined filters", "web", "app=api", [][]string{{"web/a"}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			query := listQuery(t, tc.selector, 2)
			query.Namespace = tc.namespace

			if got := collectPages(t, query, service.ListServices, serviceKey); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListServices_SortsUnorderedUpstreamResponse(t *testing.T) {
	t.Parallel()

	// The reactor fixes the upstream order, because the fake tracker may already sort its results.
	clientset := fake.NewClientset()
	clientset.PrependReactor("list", "services", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.ServiceList{Items: []corev1.Service{
			*newService("web", "a", nil),
			*newService("payments", "b", nil),
			*newService("payments", "a", nil),
		}}, nil
	})

	got := collectPages(t, listQuery(t, "", 50), newServiceService(clientset, testTimeout).ListServices, serviceKey)
	if want := [][]string{{"payments/a", "payments/b", "web/a"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected pages %v, got %v", want, got)
	}
}

func TestListServices_NilSelectorMatchesEveryService(t *testing.T) {
	t.Parallel()

	service := newServiceService(fake.NewClientset(newService("payments", "api", nil)), testTimeout)

	resp, err := service.ListServices(t.Context(), models.ListQuery{Limit: 50})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Errorf("expected 1 service, got %d", len(resp.Items))
	}
}

func TestGetServiceEndpoints_NormalisesSubsets(t *testing.T) {
	t.Parallel()

	node := "worker"
	service := newServiceService(fake.NewClientset(
		newEndpoints("payments", "api",
			coreEndpointSubset{
				Addresses:         []corev1.EndpointAddress{{IP: "10.244.0.1", NodeName: &node}, {IP: "10.244.0.2"}},
				NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.244.0.3"}},
				Ports:             []corev1.EndpointPort{{Name: "http", Port: 8080, Protocol: corev1.ProtocolTCP}},
			},
			coreEndpointSubset{NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.244.0.4"}}},
		),
		// The same name in another namespace must not be returned.
		newEndpoints("web", "api"),
	), testTimeout)

	got, err := service.GetServiceEndpoints(t.Context(), "payments", "api")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ServiceEndpoints{
		ClusterID:         testClusterID,
		ServiceName:       "api",
		Namespace:         "payments",
		ReadyAddresses:    2,
		NotReadyAddresses: 2,
		Subsets: []models.EndpointSubset{
			{
				Addresses:         []models.EndpointAddress{{IP: "10.244.0.1", NodeName: "worker"}, {IP: "10.244.0.2"}},
				NotReadyAddresses: []models.EndpointAddress{{IP: "10.244.0.3"}},
				Ports:             []models.EndpointPort{{Name: "http", Port: 8080, Protocol: "TCP"}},
			},
			{
				Addresses:         []models.EndpointAddress{},
				NotReadyAddresses: []models.EndpointAddress{{IP: "10.244.0.4"}},
				Ports:             []models.EndpointPort{},
			},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetServiceEndpoints_NoSubsetsReturnsNonNilSubsets(t *testing.T) {
	t.Parallel()

	service := newServiceService(fake.NewClientset(newEndpoints("payments", "api")), testTimeout)

	got, err := service.GetServiceEndpoints(t.Context(), "payments", "api")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ServiceEndpoints{
		ClusterID:   testClusterID,
		ServiceName: "api",
		Namespace:   "payments",
		Subsets:     []models.EndpointSubset{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetServiceEndpoints_MissingEndpointsReturnsErrEndpointsNotFound(t *testing.T) {
	t.Parallel()

	service := newServiceService(fake.NewClientset(newEndpoints("payments", "api")), testTimeout)
	tests := []struct {
		name        string
		namespace   string
		serviceName string
	}{
		{"unknown name", "payments", "missing"},
		{"same name in another namespace", "web", "api"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := service.GetServiceEndpoints(t.Context(), tc.namespace, tc.serviceName)
			if !errors.Is(err, resources.ErrEndpointsNotFound) {
				t.Errorf("expected ErrEndpointsNotFound, got %v", err)
			}
		})
	}
}

func TestServiceService_PreservesKubernetesErrors(t *testing.T) {
	t.Parallel()

	resource := corev1.Resource("services")
	tests := []struct {
		name    string
		err     error
		matches func(error) bool
	}{
		{"forbidden", apierrors.NewForbidden(resource, "", errors.New("denied")), apierrors.IsForbidden},
		{"unauthorized", apierrors.NewUnauthorized("denied"), apierrors.IsUnauthorized},
		{"server timeout", apierrors.NewServerTimeout(resource, "read", 1), apierrors.IsServerTimeout},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := newServiceService(newFailingClientset(tc.err), testTimeout)

			if _, err := service.ListServices(t.Context(), listQuery(t, "", 50)); !tc.matches(err) {
				t.Errorf("expected ListServices to preserve the %s error, got %v", tc.name, err)
			}
			_, err := service.GetServiceEndpoints(t.Context(), "payments", "api")
			if !tc.matches(err) {
				t.Errorf("expected GetServiceEndpoints to preserve the %s error, got %v", tc.name, err)
			}
			if errors.Is(err, resources.ErrEndpointsNotFound) {
				t.Error("expected an upstream failure not to be reported as missing endpoints")
			}
		})
	}
}

// serviceCalls lists every ServiceService method that reaches the Kubernetes API.
var serviceCalls = []struct {
	name string
	call func(context.Context, *resources.ServiceService) error
}{
	{"ListServices", func(ctx context.Context, service *resources.ServiceService) error {
		_, err := service.ListServices(ctx, models.ListQuery{Limit: 50})
		return err
	}},
	{"GetServiceEndpoints", func(ctx context.Context, service *resources.ServiceService) error {
		_, err := service.GetServiceEndpoints(ctx, "payments", "api")
		return err
	}},
}

func TestServiceService_BoundsUnresponsiveServer(t *testing.T) {
	t.Parallel()

	for _, tc := range serviceCalls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := newServiceService(newUnresponsiveClientset(t), 50*time.Millisecond)
			// The parent deadline only stops a hung test; the service timeout must expire first.
			ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
			defer cancel()

			if err := tc.call(ctx, service); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("expected context.DeadlineExceeded, got %v", err)
			}
			if ctx.Err() != nil {
				t.Error("expected the service timeout to expire before the caller's deadline")
			}
		})
	}
}

func TestServiceService_StopsWhenCallerCancels(t *testing.T) {
	t.Parallel()

	for _, tc := range serviceCalls {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := newServiceService(newUnresponsiveClientset(t), testTimeout)
			ctx, cancel := context.WithCancel(t.Context())
			cancel()

			if err := tc.call(ctx, service); !errors.Is(err, context.Canceled) {
				t.Errorf("expected context.Canceled, got %v", err)
			}
		})
	}
}
