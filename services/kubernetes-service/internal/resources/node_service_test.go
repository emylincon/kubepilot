package resources_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes/fake"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

type stubSyncer bool

func (s stubSyncer) HasSynced() bool { return bool(s) }

// failingNodeLister returns err from List. Other lister methods are not expected to be called.
type failingNodeLister struct {
	corev1listers.NodeLister
	err error
}

func (l failingNodeLister) List(labels.Selector) ([]*corev1.Node, error) { return nil, l.err }

func newNodeLister(t *testing.T, nodes ...*corev1.Node) corev1listers.NodeLister {
	t.Helper()

	indexer := cache.NewIndexer(cache.MetaNamespaceKeyFunc, cache.Indexers{})
	for _, node := range nodes {
		if err := indexer.Add(node); err != nil {
			t.Fatalf("failed to add node %s: %v", node.Name, err)
		}
	}
	return corev1listers.NewNodeLister(indexer)
}

func newNodeService(t *testing.T, nodes ...*corev1.Node) *resources.NodeService {
	t.Helper()
	return resources.NewNodeService(newNodeLister(t, nodes...), stubSyncer(true), testClusterID)
}

func newNode(name string, nodeLabels map[string]string, conditions ...corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name, Labels: nodeLabels},
		Status:     corev1.NodeStatus{Conditions: conditions},
	}
}

func condition(conditionType corev1.NodeConditionType, status corev1.ConditionStatus) corev1.NodeCondition {
	return corev1.NodeCondition{Type: conditionType, Status: status}
}

func nodeName(node models.Node) string { return node.Name }

// listSingleNode returns the only node served by a service that holds node.
func listSingleNode(t *testing.T, node *corev1.Node) models.Node {
	t.Helper()

	resp, err := newNodeService(t, node).ListNodes(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 node, got %d", len(resp.Items))
	}
	return resp.Items[0]
}

func TestListNodes_AssessesHealth(t *testing.T) {
	t.Parallel()

	ready := condition(corev1.NodeReady, corev1.ConditionTrue)
	notReady := condition(corev1.NodeReady, corev1.ConditionFalse)
	readyUnknown := condition(corev1.NodeReady, corev1.ConditionUnknown)
	memoryPressure := condition(corev1.NodeMemoryPressure, corev1.ConditionTrue)

	tests := []struct {
		name          string
		conditions    []corev1.NodeCondition
		unschedulable bool
		wantHealth    string
		wantStatus    string
	}{
		{"ready", []corev1.NodeCondition{ready}, false, "healthy", "Ready"},
		{
			"ready with pressure conditions false",
			[]corev1.NodeCondition{
				condition(corev1.NodeMemoryPressure, corev1.ConditionFalse),
				condition(corev1.NodeDiskPressure, corev1.ConditionFalse),
				condition(corev1.NodePIDPressure, corev1.ConditionFalse),
				condition(corev1.NodeNetworkUnavailable, corev1.ConditionFalse),
				ready,
			},
			false, "healthy", "Ready",
		},
		{
			"ready with pressure unknown",
			[]corev1.NodeCondition{condition(corev1.NodeMemoryPressure, corev1.ConditionUnknown), ready},
			false, "healthy", "Ready",
		},
		{"memory pressure", []corev1.NodeCondition{memoryPressure, ready}, false, "degraded", "Ready"},
		{
			"disk pressure",
			[]corev1.NodeCondition{condition(corev1.NodeDiskPressure, corev1.ConditionTrue), ready},
			false, "degraded", "Ready",
		},
		{
			"pid pressure",
			[]corev1.NodeCondition{condition(corev1.NodePIDPressure, corev1.ConditionTrue), ready},
			false, "degraded", "Ready",
		},
		{
			"network unavailable",
			[]corev1.NodeCondition{condition(corev1.NodeNetworkUnavailable, corev1.ConditionTrue), ready},
			false, "degraded", "Ready",
		},
		{"unschedulable", []corev1.NodeCondition{ready}, true, "degraded", "Ready"},
		{"not ready", []corev1.NodeCondition{notReady}, false, "unhealthy", "NotReady"},
		{"not ready outranks degraded", []corev1.NodeCondition{memoryPressure, notReady}, true, "unhealthy", "NotReady"},
		{"ready unknown", []corev1.NodeCondition{readyUnknown}, false, "unknown", "Unknown"},
		{"unknown outranks degraded", []corev1.NodeCondition{memoryPressure, readyUnknown}, true, "unknown", "Unknown"},
		{"no conditions", nil, false, "unknown", "Unknown"},
		{"ready condition missing", []corev1.NodeCondition{memoryPressure}, false, "unknown", "Unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			node := newNode("worker", nil, tc.conditions...)
			node.Spec.Unschedulable = tc.unschedulable

			got := listSingleNode(t, node)
			if got.Health != tc.wantHealth {
				t.Errorf("expected health %q, got %q", tc.wantHealth, got.Health)
			}
			if got.Status != tc.wantStatus {
				t.Errorf("expected status %q, got %q", tc.wantStatus, got.Status)
			}
			if got.Schedulable == tc.unschedulable {
				t.Errorf("expected schedulable %t, got %t", !tc.unschedulable, got.Schedulable)
			}
		})
	}
}

func TestListNodes_ExtractsRoles(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		labels map[string]string
		want   []string
	}{
		{"no labels", nil, []string{}},
		{"no role labels", map[string]string{"kubernetes.io/hostname": "worker"}, []string{}},
		{"control plane", map[string]string{"node-role.kubernetes.io/control-plane": ""}, []string{"control-plane"}},
		{"worker", map[string]string{"node-role.kubernetes.io/worker": "true"}, []string{"worker"}},
		{"legacy", map[string]string{"kubernetes.io/role": "master"}, []string{"master"}},
		{
			"multiple are sorted",
			map[string]string{
				"node-role.kubernetes.io/worker":        "",
				"node-role.kubernetes.io/control-plane": "",
				"kubernetes.io/role":                    "ingress",
			},
			[]string{"control-plane", "ingress", "worker"},
		},
		{
			"duplicates are removed",
			map[string]string{"node-role.kubernetes.io/worker": "", "kubernetes.io/role": "worker"},
			[]string{"worker"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := listSingleNode(t, newNode("worker", tc.labels))
			if !reflect.DeepEqual(got.Roles, tc.want) {
				t.Errorf("expected roles %#v, got %#v", tc.want, got.Roles)
			}
		})
	}
}

func TestListNodes_NormalisesNode(t *testing.T) {
	t.Parallel()

	node := newNode("worker", map[string]string{"zone": "a"}, corev1.NodeCondition{
		Type:               corev1.NodeReady,
		Status:             corev1.ConditionTrue,
		Reason:             "KubeletReady",
		Message:            "kubelet is posting ready status",
		LastTransitionTime: createdAt,
	})
	node.CreationTimestamp = createdAt
	node.Status.NodeInfo.KubeletVersion = "v1.34.0"
	node.Status.Capacity = corev1.ResourceList{
		corev1.ResourceCPU:              resource.MustParse("4"),
		corev1.ResourceMemory:           resource.MustParse("8Gi"),
		corev1.ResourcePods:             resource.MustParse("110"),
		corev1.ResourceEphemeralStorage: resource.MustParse("100Gi"),
	}
	node.Status.Allocatable = corev1.ResourceList{
		corev1.ResourceCPU:              resource.MustParse("3500m"),
		corev1.ResourceMemory:           resource.MustParse("7Gi"),
		corev1.ResourcePods:             resource.MustParse("100"),
		corev1.ResourceEphemeralStorage: resource.MustParse("90Gi"),
	}

	createdAtStr := createdAtUTC
	want := models.Node{
		ClusterID:      testClusterID,
		Name:           "worker",
		Health:         "healthy",
		Status:         "Ready",
		Schedulable:    true,
		Roles:          []string{},
		KubeletVersion: "v1.34.0",
		Conditions: []models.NodeCondition{{
			Type:               "Ready",
			Status:             "True",
			Reason:             "KubeletReady",
			Message:            "kubelet is posting ready status",
			LastTransitionTime: &createdAtStr,
		}},
		Capacity:    models.NodeResources{CPU: "4", Memory: "8Gi", Pods: "110", EphemeralStorage: "100Gi"},
		Allocatable: models.NodeResources{CPU: "3500m", Memory: "7Gi", Pods: "100", EphemeralStorage: "90Gi"},
		Labels:      map[string]string{"zone": "a"},
		CreatedAt:   &createdAtStr,
	}
	if got := listSingleNode(t, node); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestListNodes_MissingFieldsUseEmptyValues(t *testing.T) {
	t.Parallel()

	got := listSingleNode(t, newNode("bare", nil))

	if got.Labels == nil || len(got.Labels) != 0 {
		t.Errorf("expected empty non-nil labels, got %#v", got.Labels)
	}
	if got.Conditions == nil || len(got.Conditions) != 0 {
		t.Errorf("expected empty non-nil conditions, got %#v", got.Conditions)
	}
	if got.CreatedAt != nil {
		t.Errorf("expected nil created_at, got %q", *got.CreatedAt)
	}
}

func TestListNodes_EmptyCacheReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	resp, err := newNodeService(t).ListNodes(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Node]{
		Items:     []models.Node{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListNodes_FiltersAndPaginatesInNameOrder(t *testing.T) {
	t.Parallel()

	east := map[string]string{"region": "east"}
	west := map[string]string{"region": "west"}
	tests := []struct {
		name     string
		selector string
		want     [][]string
	}{
		{"all nodes", "", [][]string{{"a", "b"}, {"c", "d"}, {"e"}}},
		{"selected nodes", "region=east", [][]string{{"a", "c"}, {"e"}}},
		{"no match", "region=north", [][]string{{}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := newNodeService(t,
				newNode("e", east), newNode("b", west), newNode("d", west), newNode("a", east), newNode("c", east),
			)

			got := collectPages(t, listQuery(t, tc.selector, 2), service.ListNodes, nodeName)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListNodes_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	// A partially filled cache must not be served as if it were complete.
	service := resources.NewNodeService(newNodeLister(t, newNode("partial", nil)), stubSyncer(false), testClusterID)

	resp, err := service.ListNodes(t.Context(), listQuery(t, "", 50))
	if !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Errorf("expected ErrCacheNotSynced, got %v", err)
	}
	if len(resp.Items) != 0 {
		t.Errorf("expected no nodes from an unsynced cache, got %d", len(resp.Items))
	}
}

func TestListNodes_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	lister := failingNodeLister{err: apierrors.NewServiceUnavailable("unavailable")}
	service := resources.NewNodeService(lister, stubSyncer(true), testClusterID)

	_, err := service.ListNodes(t.Context(), listQuery(t, "", 50))
	if !apierrors.IsServiceUnavailable(err) {
		t.Errorf("expected the lister error to be preserved, got %v", err)
	}
}

func TestListNodes_WithWatcherManager(t *testing.T) {
	t.Parallel()

	clientset := fake.NewClientset(
		newNode("worker-b", map[string]string{"node-role.kubernetes.io/worker": ""}, condition(corev1.NodeReady, corev1.ConditionTrue)),
		newNode("worker-a", map[string]string{"node-role.kubernetes.io/control-plane": ""}, condition(corev1.NodeReady, corev1.ConditionTrue)),
	)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	manager, err := watchers.NewManager(clientset, 0, logger)
	if err != nil {
		t.Fatalf("failed to create watcher manager: %v", err)
	}
	service := resources.NewNodeService(manager.Nodes(), manager, testClusterID)

	if _, err := service.ListNodes(t.Context(), listQuery(t, "", 50)); !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Fatalf("expected ErrCacheNotSynced before manager starts, got %v", err)
	}

	watchCtx, cancelWatch := context.WithCancel(t.Context())
	manager.Start(watchCtx)
	t.Cleanup(func() {
		cancelWatch()
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelShutdown()
		if err := manager.Shutdown(shutdownCtx); err != nil {
			t.Errorf("failed to shut down watcher manager: %v", err)
		}
	})

	syncCtx, cancelSync := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelSync()
	if err := manager.WaitForCacheSync(syncCtx); err != nil {
		t.Fatalf("failed to sync watcher caches: %v", err)
	}

	resp, err := service.ListNodes(t.Context(), listQuery(t, "", 50))
	if err != nil {
		t.Fatalf("expected no error after cache sync, got %v", err)
	}
	gotNames := make([]string, 0, len(resp.Items))
	for _, item := range resp.Items {
		gotNames = append(gotNames, item.Name)
	}
	wantNames := []string{"worker-a", "worker-b"}
	if !reflect.DeepEqual(gotNames, wantNames) {
		t.Errorf("expected node names %v, got %v", wantNames, gotNames)
	}
}
