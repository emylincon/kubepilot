package resources_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	testClusterID = "kind-local"

	// testTimeout is long enough that only a hung call reaches it.
	testTimeout = 10 * time.Second
)

// createdAt uses a non-UTC zone so that tests detect timestamps that are not converted to UTC.
var createdAt = metav1.NewTime(time.Date(2026, 1, 2, 5, 4, 5, 0, time.FixedZone("UTC+2", 2*60*60)))

const createdAtUTC = "2026-01-02T03:04:05Z"

func listQuery(t *testing.T, selector string, limit int) models.ListQuery {
	t.Helper()

	parsed, err := labels.Parse(selector)
	if err != nil {
		t.Fatalf("failed to parse selector %q: %v", selector, err)
	}
	return models.ListQuery{LabelSelector: parsed, Limit: limit}
}

// collectPages follows next cursors to the end and returns the item names on each page.
func collectPages[T any](
	t *testing.T,
	query models.ListQuery,
	list func(context.Context, models.ListQuery) (models.ListResponse[T], error),
	nameOf func(T) string,
) [][]string {
	t.Helper()

	const maxPages = 10
	var pages [][]string
	for range maxPages {
		resp, err := list(t.Context(), query)
		if err != nil {
			t.Fatalf("failed to list page %d: %v", len(pages)+1, err)
		}
		if resp.Limit != query.Limit {
			t.Errorf("expected limit %d, got %d", query.Limit, resp.Limit)
		}
		names := make([]string, 0, len(resp.Items))
		for _, item := range resp.Items {
			names = append(names, nameOf(item))
		}
		pages = append(pages, names)
		if resp.NextCursor == "" {
			return pages
		}
		query.Offset, err = models.DecodeCursor(resp.NextCursor)
		if err != nil {
			t.Fatalf("failed to decode next cursor: %v", err)
		}
	}
	t.Fatalf("pagination did not finish within %d pages", maxPages)
	return nil
}

func newNamespace(name string, nsLabels map[string]string) *corev1.Namespace {
	return &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: nsLabels},
		Status:     corev1.NamespaceStatus{Phase: corev1.NamespaceActive},
	}
}

func namespaceName(namespace models.Namespace) string { return namespace.Name }

func TestListNamespaces_EmptyClusterReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	service := resources.NewNamespaceService(fake.NewClientset().CoreV1().Namespaces(), testClusterID, testTimeout)

	resp, err := service.ListNamespaces(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Namespace]{
		Items:     []models.Namespace{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListNamespaces_NormalisesAndSortsByName(t *testing.T) {
	t.Parallel()

	payments := newNamespace("payments", map[string]string{"team": "payments"})
	payments.CreationTimestamp = createdAt
	legacy := newNamespace("legacy", nil)
	legacy.Status.Phase = corev1.NamespaceTerminating

	// The reactor fixes the upstream order, because the fake tracker may already sort by name.
	clientset := fake.NewClientset()
	clientset.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.NamespaceList{Items: []corev1.Namespace{*payments, *legacy}}, nil
	})
	service := resources.NewNamespaceService(clientset.CoreV1().Namespaces(), testClusterID, testTimeout)

	resp, err := service.ListNamespaces(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	createdAtStr := createdAtUTC
	want := []models.Namespace{
		{
			ClusterID: testClusterID,
			Name:      "legacy",
			Status:    "Terminating",
			Labels:    map[string]string{},
			CreatedAt: nil,
		},
		{
			ClusterID: testClusterID,
			Name:      "payments",
			Status:    "Active",
			Labels:    map[string]string{"team": "payments"},
			CreatedAt: &createdAtStr,
		},
	}
	if !reflect.DeepEqual(resp.Items, want) {
		t.Errorf("expected items %#v, got %#v", want, resp.Items)
	}
}

func TestListNamespaces_FiltersByLabelSelector(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		selector string
		want     [][]string
	}{
		{"equality", "env=prod", [][]string{{"billing", "payments"}}},
		{"set based", "env in (dev)", [][]string{{"sandbox"}}},
		{"no match", "env=staging", [][]string{{}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := resources.NewNamespaceService(fake.NewClientset(
				newNamespace("sandbox", map[string]string{"env": "dev"}),
				newNamespace("payments", map[string]string{"env": "prod"}),
				newNamespace("billing", map[string]string{"env": "prod"}),
				newNamespace("unlabelled", nil),
			).CoreV1().Namespaces(), testClusterID, testTimeout)

			got := collectPages(t, listQuery(t, tc.selector, 50), service.ListNamespaces, namespaceName)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListNamespaces_PaginatesInNameOrder(t *testing.T) {
	t.Parallel()

	service := resources.NewNamespaceService(fake.NewClientset(
		newNamespace("e", nil),
		newNamespace("b", nil),
		newNamespace("d", nil),
		newNamespace("a", nil),
		newNamespace("c", nil),
	).CoreV1().Namespaces(), testClusterID, testTimeout)

	got := collectPages(t, listQuery(t, "", 2), service.ListNamespaces, namespaceName)
	want := [][]string{{"a", "b"}, {"c", "d"}, {"e"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected pages %v, got %v", want, got)
	}
}

func TestListNamespaces_PreservesKubernetesErrors(t *testing.T) {
	t.Parallel()

	namespaces := schema.GroupResource{Resource: "namespaces"}
	tests := []struct {
		name    string
		err     error
		matches func(error) bool
	}{
		{"forbidden", apierrors.NewForbidden(namespaces, "", errors.New("denied")), apierrors.IsForbidden},
		{"unauthorized", apierrors.NewUnauthorized("denied"), apierrors.IsUnauthorized},
		{"server timeout", apierrors.NewServerTimeout(namespaces, "list", 1), apierrors.IsServerTimeout},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			clientset := fake.NewClientset()
			clientset.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
				return true, nil, tc.err
			})
			service := resources.NewNamespaceService(clientset.CoreV1().Namespaces(), testClusterID, testTimeout)

			_, err := service.ListNamespaces(t.Context(), listQuery(t, "", 50))
			if !tc.matches(err) {
				t.Errorf("expected the %s error to be preserved, got %v", tc.name, err)
			}
		})
	}
}

// newUnresponsiveClientset uses a real HTTP client because the fake clientset ignores contexts.
func newUnresponsiveClientset(t *testing.T) clientgo.Interface {
	t.Helper()

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		server.Close()
	})

	clientset, err := clientgo.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatalf("failed to create clientset: %v", err)
	}
	return clientset
}

func TestListNamespaces_BoundsUnresponsiveServer(t *testing.T) {
	t.Parallel()

	service := resources.NewNamespaceService(newUnresponsiveClientset(t).CoreV1().Namespaces(), testClusterID, 50*time.Millisecond)
	// The parent deadline only stops a hung test; the service timeout must expire first.
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	_, err := service.ListNamespaces(ctx, listQuery(t, "", 50))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected context.DeadlineExceeded, got %v", err)
	}
	if ctx.Err() != nil {
		t.Error("expected the service timeout to expire before the caller's deadline")
	}
}

func TestListNamespaces_StopsWhenCallerCancels(t *testing.T) {
	t.Parallel()

	service := resources.NewNamespaceService(newUnresponsiveClientset(t).CoreV1().Namespaces(), testClusterID, testTimeout)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := service.ListNamespaces(ctx, listQuery(t, "", 50))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}
