package resources_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgo "k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	appsv1listers "k8s.io/client-go/listers/apps/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const revisionAnnotation = "deployment.kubernetes.io/revision"

// replicaSetClient adapts a clientset to resources.ReplicaSetClient.
type replicaSetClient struct {
	clientset clientgo.Interface
}

func (c replicaSetClient) List(
	ctx context.Context, namespace string, opts metav1.ListOptions,
) (*appsv1.ReplicaSetList, error) {
	return c.clientset.AppsV1().ReplicaSets(namespace).List(ctx, opts)
}

// failingReplicaSetClient returns err from every call.
type failingReplicaSetClient struct {
	err error
}

func (c failingReplicaSetClient) List(
	context.Context, string, metav1.ListOptions,
) (*appsv1.ReplicaSetList, error) {
	return nil, c.err
}

// failingDeploymentLister returns err from every read, whichever lister method the service uses.
type failingDeploymentLister struct {
	err error
}

func (l failingDeploymentLister) List(labels.Selector) ([]*appsv1.Deployment, error) {
	return nil, l.err
}

func (l failingDeploymentLister) Deployments(string) appsv1listers.DeploymentNamespaceLister {
	return failingDeploymentNamespaceLister(l)
}

type failingDeploymentNamespaceLister struct {
	err error
}

func (l failingDeploymentNamespaceLister) List(labels.Selector) ([]*appsv1.Deployment, error) {
	return nil, l.err
}

func (l failingDeploymentNamespaceLister) Get(string) (*appsv1.Deployment, error) {
	return nil, l.err
}

func newDeploymentLister(t *testing.T, deployments ...*appsv1.Deployment) appsv1listers.DeploymentLister {
	t.Helper()

	indexer := cache.NewIndexer(
		cache.MetaNamespaceKeyFunc,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	for _, deployment := range deployments {
		if err := indexer.Add(deployment); err != nil {
			t.Fatalf("failed to add deployment %s/%s: %v", deployment.Namespace, deployment.Name, err)
		}
	}
	return appsv1listers.NewDeploymentLister(indexer)
}

func newDeploymentService(t *testing.T, deployments ...*appsv1.Deployment) *resources.DeploymentService {
	t.Helper()

	return resources.NewDeploymentService(
		newDeploymentLister(t, deployments...),
		replicaSetClient{fake.NewClientset()},
		stubSyncer(true),
		testClusterID,
		testTimeout,
	)
}

// newDeployment returns a fully updated deployment with available of desired replicas serving.
func newDeployment(namespace, name string, desired, available int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec:       appsv1.DeploymentSpec{Replicas: &desired},
		Status: appsv1.DeploymentStatus{
			Replicas:            desired,
			UpdatedReplicas:     desired,
			ReadyReplicas:       available,
			AvailableReplicas:   available,
			UnavailableReplicas: desired - available,
		},
	}
}

func withDeploymentLabels(deployment *appsv1.Deployment, deploymentLabels map[string]string) *appsv1.Deployment {
	deployment.Labels = deploymentLabels
	return deployment
}

func withDeploymentCondition(
	deployment *appsv1.Deployment,
	conditionType appsv1.DeploymentConditionType,
	status corev1.ConditionStatus,
	reason string,
) *appsv1.Deployment {
	deployment.Status.Conditions = append(deployment.Status.Conditions, appsv1.DeploymentCondition{
		Type: conditionType, Status: status, Reason: reason,
	})
	return deployment
}

// withRevision sets the UID that ReplicaSets refer to and the current rollout revision.
func withRevision(deployment *appsv1.Deployment, uid types.UID, revision string) *appsv1.Deployment {
	deployment.UID = uid
	deployment.Annotations = map[string]string{revisionAnnotation: revision}
	return deployment
}

// newReplicaSet returns a ReplicaSet owned by the deployment called ownerName with ownerUID.
func newReplicaSet(namespace, name, ownerName string, ownerUID types.UID, revision string) *appsv1.ReplicaSet {
	isController := true
	return &appsv1.ReplicaSet{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:   namespace,
			Name:        name,
			Annotations: map[string]string{revisionAnnotation: revision},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "apps/v1",
				Kind:       "Deployment",
				Name:       ownerName,
				UID:        ownerUID,
				Controller: &isController,
			}},
		},
	}
}

func deploymentKey(deployment models.Deployment) string {
	return deployment.Namespace + "/" + deployment.Name
}

func getDeployment(t *testing.T, deployment *appsv1.Deployment) models.Deployment {
	t.Helper()

	got, err := newDeploymentService(t, deployment).GetDeployment(t.Context(), deployment.Namespace, deployment.Name)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return got
}

func getHistory(
	t *testing.T, deployment *appsv1.Deployment, replicaSets ...runtime.Object,
) models.DeploymentHistory {
	t.Helper()

	service := resources.NewDeploymentService(
		newDeploymentLister(t, deployment),
		replicaSetClient{fake.NewClientset(replicaSets...)},
		stubSyncer(true),
		testClusterID,
		testTimeout,
	)
	history, err := service.GetDeploymentHistory(t.Context(), deployment.Namespace, deployment.Name)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return history
}

func revisionNumbers(history models.DeploymentHistory) []int64 {
	numbers := make([]int64, 0, len(history.Revisions))
	for _, revision := range history.Revisions {
		numbers = append(numbers, revision.Revision)
	}
	return numbers
}

func currentReplicaSets(history models.DeploymentHistory) []string {
	names := []string{}
	for _, revision := range history.Revisions {
		if revision.IsCurrent {
			names = append(names, revision.ReplicaSet)
		}
	}
	return names
}

func replicaSetNames(history models.DeploymentHistory) []string {
	names := make([]string, 0, len(history.Revisions))
	for _, revision := range history.Revisions {
		names = append(names, revision.ReplicaSet)
	}
	return names
}

func TestGetDeployment_ClassifiesHealth(t *testing.T) {
	t.Parallel()

	const namespace, name = "payments", "api"
	with := func(deployment *appsv1.Deployment, change func(*appsv1.Deployment)) *appsv1.Deployment {
		change(deployment)
		return deployment
	}

	tests := []struct {
		name       string
		deployment *appsv1.Deployment
		wantHealth string
	}{
		{"all replicas available", newDeployment(namespace, name, 3, 3), "healthy"},
		{"scaled to zero", newDeployment(namespace, name, 0, 0), "healthy"},
		{
			"scaled to zero ignores the available condition",
			withDeploymentCondition(newDeployment(namespace, name, 0, 0),
				appsv1.DeploymentAvailable, corev1.ConditionFalse, "MinimumReplicasUnavailable"),
			"healthy",
		},
		{
			"unset replicas default to one available",
			with(newDeployment(namespace, name, 1, 1), func(d *appsv1.Deployment) { d.Spec.Replicas = nil }),
			"healthy",
		},
		{
			"favourable conditions",
			withDeploymentCondition(
				withDeploymentCondition(newDeployment(namespace, name, 2, 2),
					appsv1.DeploymentProgressing, corev1.ConditionTrue, "NewReplicaSetAvailable"),
				appsv1.DeploymentReplicaFailure, corev1.ConditionFalse, ""),
			"healthy",
		},
		{
			"paused rollout reports unknown progress",
			withDeploymentCondition(newDeployment(namespace, name, 2, 2),
				appsv1.DeploymentProgressing, corev1.ConditionUnknown, "DeploymentPaused"),
			"healthy",
		},

		{"some replicas available", newDeployment(namespace, name, 3, 1), "degraded"},
		{
			"ready replicas below desired",
			with(newDeployment(namespace, name, 3, 3), func(d *appsv1.Deployment) { d.Status.ReadyReplicas = 2 }),
			"degraded",
		},
		{
			"updated replicas below desired",
			with(newDeployment(namespace, name, 3, 3), func(d *appsv1.Deployment) { d.Status.UpdatedReplicas = 1 }),
			"degraded",
		},
		{
			"surge replica unavailable",
			with(newDeployment(namespace, name, 3, 3), func(d *appsv1.Deployment) { d.Status.UnavailableReplicas = 1 }),
			"degraded",
		},
		{
			"available condition false",
			withDeploymentCondition(newDeployment(namespace, name, 3, 3),
				appsv1.DeploymentAvailable, corev1.ConditionFalse, "MinimumReplicasUnavailable"),
			"degraded",
		},

		{"no replicas available", newDeployment(namespace, name, 3, 0), "unhealthy"},
		{
			"unset replicas default to one unavailable",
			with(newDeployment(namespace, name, 1, 0), func(d *appsv1.Deployment) { d.Spec.Replicas = nil }),
			"unhealthy",
		},
		{
			"progress deadline exceeded outranks available replicas",
			withDeploymentCondition(newDeployment(namespace, name, 3, 3),
				appsv1.DeploymentProgressing, corev1.ConditionFalse, "ProgressDeadlineExceeded"),
			"unhealthy",
		},
		{
			"replica failure outranks partial availability",
			withDeploymentCondition(newDeployment(namespace, name, 3, 2),
				appsv1.DeploymentReplicaFailure, corev1.ConditionTrue, "FailedCreate"),
			"unhealthy",
		},
		{
			"replica failure while scaled to zero",
			withDeploymentCondition(newDeployment(namespace, name, 0, 0),
				appsv1.DeploymentReplicaFailure, corev1.ConditionTrue, "FailedDelete"),
			"unhealthy",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := getDeployment(t, tc.deployment); got.Health != tc.wantHealth {
				t.Errorf("expected health %q, got %q", tc.wantHealth, got.Health)
			}
		})
	}
}

func TestGetDeployment_NormalisesDeployment(t *testing.T) {
	t.Parallel()

	desired := int32(4)
	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         "payments",
			Name:              "api",
			Labels:            map[string]string{"app": "api"},
			CreationTimestamp: createdAt,
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: &desired,
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RollingUpdateDeploymentStrategyType},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{
				{Name: "app", Image: "api:1.0"},
				{Name: "proxy", Image: "proxy:2.0"},
			}}},
		},
		// Every count differs, so a swapped field is detected.
		Status: appsv1.DeploymentStatus{
			ReadyReplicas:       2,
			AvailableReplicas:   1,
			UpdatedReplicas:     3,
			UnavailableReplicas: 5,
			Conditions: []appsv1.DeploymentCondition{{
				Type:               appsv1.DeploymentAvailable,
				Status:             corev1.ConditionFalse,
				Reason:             "MinimumReplicasUnavailable",
				Message:            "Deployment does not have minimum availability.",
				LastTransitionTime: createdAt,
			}},
		},
	}

	timestamp := createdAtUTC
	want := models.Deployment{
		ClusterID:           testClusterID,
		Name:                "api",
		Namespace:           "payments",
		Replicas:            4,
		ReadyReplicas:       2,
		AvailableReplicas:   1,
		UpdatedReplicas:     3,
		UnavailableReplicas: 5,
		Health:              "degraded",
		Strategy:            "RollingUpdate",
		Images:              []string{"api:1.0", "proxy:2.0"},
		Conditions: []models.DeploymentCondition{{
			Type:               "Available",
			Status:             "False",
			Reason:             "MinimumReplicasUnavailable",
			Message:            "Deployment does not have minimum availability.",
			LastTransitionTime: &timestamp,
		}},
		Labels:    map[string]string{"app": "api"},
		CreatedAt: &timestamp,
	}
	if got := getDeployment(t, deployment); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetDeployment_MissingFieldsUseEmptyValues(t *testing.T) {
	t.Parallel()

	got := getDeployment(t, &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "payments", Name: "bare"}})

	if got.Replicas != 1 {
		t.Errorf("expected unset replicas to default to 1, got %d", got.Replicas)
	}
	if got.Images == nil || len(got.Images) != 0 {
		t.Errorf("expected empty non-nil images, got %#v", got.Images)
	}
	if got.Conditions == nil || len(got.Conditions) != 0 {
		t.Errorf("expected empty non-nil conditions, got %#v", got.Conditions)
	}
	if got.Labels == nil || len(got.Labels) != 0 {
		t.Errorf("expected empty non-nil labels, got %#v", got.Labels)
	}
	if got.CreatedAt != nil {
		t.Errorf("expected nil created_at, got %q", *got.CreatedAt)
	}
}

func TestGetDeployment_DoesNotExposeEnvironmentOrAnnotations(t *testing.T) {
	t.Parallel()

	const sensitiveValue = "hunter2"
	deployment := newDeployment("payments", "api", 1, 1)
	deployment.Annotations = map[string]string{"config": sensitiveValue}
	deployment.Spec.Template.Spec.Containers = []corev1.Container{{
		Name: "app", Image: "api:1.0", Env: []corev1.EnvVar{{Name: "PASSWORD", Value: sensitiveValue}},
	}}

	body, err := json.Marshal(getDeployment(t, deployment))
	if err != nil {
		t.Fatalf("failed to marshal deployment: %v", err)
	}
	if strings.Contains(string(body), sensitiveValue) {
		t.Errorf("expected environment and annotation values to be omitted, got %s", body)
	}
}

func TestGetDeployment_DoesNotShareLabelsWithCache(t *testing.T) {
	t.Parallel()

	deployment := withDeploymentLabels(newDeployment("payments", "api", 1, 1), map[string]string{"app": "api"})
	got := getDeployment(t, deployment)
	got.Labels["app"] = "changed"

	if deployment.Labels["app"] != "api" {
		t.Error("expected changes to a returned deployment not to reach the informer cache")
	}
}

func TestDeploymentService_MissingDeploymentReturnsErrDeploymentNotFound(t *testing.T) {
	t.Parallel()

	// The failing client shows that a missing deployment is reported before ReplicaSets are read.
	service := resources.NewDeploymentService(
		newDeploymentLister(t, newDeployment("payments", "api", 1, 1)),
		failingReplicaSetClient{err: errors.New("unexpected ReplicaSet request")},
		stubSyncer(true),
		testClusterID,
		testTimeout,
	)
	tests := []struct {
		name           string
		namespace      string
		deploymentName string
	}{
		{"unknown name", "payments", "missing"},
		{"same name in another namespace", "web", "api"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := service.GetDeployment(t.Context(), tc.namespace, tc.deploymentName)
			if !errors.Is(err, resources.ErrDeploymentNotFound) {
				t.Errorf("expected ErrDeploymentNotFound from GetDeployment, got %v", err)
			}
			_, err = service.GetDeploymentHistory(t.Context(), tc.namespace, tc.deploymentName)
			if !errors.Is(err, resources.ErrDeploymentNotFound) {
				t.Errorf("expected ErrDeploymentNotFound from GetDeploymentHistory, got %v", err)
			}
		})
	}
}

func TestListDeployments_EmptyCacheReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	resp, err := newDeploymentService(t).ListDeployments(t.Context(), listQuery(t, "", 50), "")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Deployment]{
		Items:     []models.Deployment{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListDeployments_FiltersAndPaginatesInNamespaceNameOrder(t *testing.T) {
	t.Parallel()

	api := map[string]string{"app": "api"}
	service := newDeploymentService(t,
		withDeploymentLabels(newDeployment("web", "a", 1, 1), api),
		newDeployment("payments", "c", 2, 0),
		withDeploymentLabels(newDeployment("payments", "b", 2, 1), api),
		newDeployment("web", "d", 0, 0),
		withDeploymentLabels(newDeployment("payments", "a", 1, 1), api),
	)

	tests := []struct {
		name      string
		namespace string
		selector  string
		status    string
		want      [][]string
	}{
		{"all deployments", "", "", "", [][]string{{"payments/a", "payments/b"}, {"payments/c", "web/a"}, {"web/d"}}},
		{"namespace", "payments", "", "", [][]string{{"payments/a", "payments/b"}, {"payments/c"}}},
		{"empty namespace", "missing", "", "", [][]string{{}}},
		{"label selector", "", "app=api", "", [][]string{{"payments/a", "payments/b"}, {"web/a"}}},
		{"healthy", "", "", "healthy", [][]string{{"payments/a", "web/a"}, {"web/d"}}},
		{"degraded", "", "", "degraded", [][]string{{"payments/b"}}},
		{"unhealthy", "", "", "unhealthy", [][]string{{"payments/c"}}},
		{"status ignores case", "", "", "UnHealthy", [][]string{{"payments/c"}}},
		{"status needs a whole match", "", "", "health", [][]string{{}}},
		{"combined filters", "payments", "app=api", "healthy", [][]string{{"payments/a"}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			query := listQuery(t, tc.selector, 2)
			query.Namespace = tc.namespace
			list := func(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Deployment], error) {
				return service.ListDeployments(ctx, query, tc.status)
			}

			if got := collectPages(t, query, list, deploymentKey); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListDeployments_NilSelectorMatchesEveryDeployment(t *testing.T) {
	t.Parallel()

	service := newDeploymentService(t, newDeployment("payments", "api", 1, 1))

	resp, err := service.ListDeployments(t.Context(), models.ListQuery{Limit: 50}, "")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Errorf("expected 1 deployment, got %d", len(resp.Items))
	}
}

func TestDeploymentService_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	// A partially filled cache must not be served as if it were complete.
	service := resources.NewDeploymentService(
		newDeploymentLister(t, newDeployment("payments", "partial", 1, 1)),
		replicaSetClient{fake.NewClientset()},
		stubSyncer(false),
		testClusterID,
		testTimeout,
	)

	resp, err := service.ListDeployments(t.Context(), listQuery(t, "", 50), "")
	if !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Errorf("expected ErrCacheNotSynced from ListDeployments, got %v", err)
	}
	if len(resp.Items) != 0 {
		t.Errorf("expected no deployments from an unsynced cache, got %d", len(resp.Items))
	}

	// A deployment missing from an unsynced cache may still exist, so it is not reported as missing.
	for _, name := range []string{"partial", "missing"} {
		if _, err := service.GetDeployment(t.Context(), "payments", name); !errors.Is(err, resources.ErrCacheNotSynced) {
			t.Errorf("expected ErrCacheNotSynced from GetDeployment for %q, got %v", name, err)
		}
		if _, err := service.GetDeploymentHistory(t.Context(), "payments", name); !errors.Is(err, resources.ErrCacheNotSynced) {
			t.Errorf("expected ErrCacheNotSynced from GetDeploymentHistory for %q, got %v", name, err)
		}
	}
}

func TestDeploymentService_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	service := resources.NewDeploymentService(
		failingDeploymentLister{err: apierrors.NewServiceUnavailable("unavailable")},
		replicaSetClient{fake.NewClientset()},
		stubSyncer(true),
		testClusterID,
		testTimeout,
	)

	for _, namespace := range []string{"", "payments"} {
		query := listQuery(t, "", 50)
		query.Namespace = namespace
		if _, err := service.ListDeployments(t.Context(), query, ""); !apierrors.IsServiceUnavailable(err) {
			t.Errorf("expected ListDeployments to preserve the lister error for namespace %q, got %v", namespace, err)
		}
	}
	if _, err := service.GetDeployment(t.Context(), "payments", "api"); !apierrors.IsServiceUnavailable(err) {
		t.Errorf("expected GetDeployment to preserve the lister error, got %v", err)
	}
	if _, err := service.GetDeploymentHistory(t.Context(), "payments", "api"); !apierrors.IsServiceUnavailable(err) {
		t.Errorf("expected GetDeploymentHistory to preserve the lister error, got %v", err)
	}
}

func TestGetDeploymentHistory_NormalisesRevisionsNewestFirst(t *testing.T) {
	t.Parallel()

	previous := newReplicaSet("payments", "api-old", "api", "uid-api", "1")
	previous.Spec.Replicas = new(int32)
	previous.Spec.Template.Spec.Containers = []corev1.Container{{Name: "app", Image: "api:1.0"}}

	replicas := int32(3)
	current := newReplicaSet("payments", "api-new", "api", "uid-api", "2")
	current.CreationTimestamp = createdAt
	current.Spec.Replicas = &replicas
	current.Spec.Template.Spec.Containers = []corev1.Container{
		{Name: "app", Image: "api:2.0"},
		{Name: "proxy", Image: "proxy:2.0"},
	}
	current.Status = appsv1.ReplicaSetStatus{Replicas: replicas, ReadyReplicas: 2, AvailableReplicas: 1}

	got := getHistory(t, withRevision(newDeployment("payments", "api", 3, 1), "uid-api", "2"), previous, current)

	timestamp := createdAtUTC
	want := models.DeploymentHistory{
		ClusterID:       testClusterID,
		Deployment:      "api",
		Namespace:       "payments",
		CurrentRevision: 2,
		Revisions: []models.DeploymentRevision{
			{
				Revision:          2,
				ReplicaSet:        "api-new",
				Images:            []string{"api:2.0", "proxy:2.0"},
				Replicas:          3,
				ReadyReplicas:     2,
				AvailableReplicas: 1,
				IsCurrent:         true,
				CreatedAt:         &timestamp,
			},
			{Revision: 1, ReplicaSet: "api-old", Images: []string{"api:1.0"}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetDeploymentHistory_SortsRevisionsNumerically(t *testing.T) {
	t.Parallel()

	// Sorting the annotations as text would place revision 9 before revision 10.
	var replicaSets []runtime.Object
	for _, revision := range []int{9, 2, 10, 1} {
		text := strconv.Itoa(revision)
		replicaSets = append(replicaSets, newReplicaSet("payments", "api-"+text, "api", "uid-api", text))
	}

	got := getHistory(t, withRevision(newDeployment("payments", "api", 1, 1), "uid-api", "10"), replicaSets...)

	if want := []int64{10, 9, 2, 1}; !reflect.DeepEqual(revisionNumbers(got), want) {
		t.Errorf("expected revisions %v, got %v", want, revisionNumbers(got))
	}
	if want := []string{"api-10"}; !reflect.DeepEqual(currentReplicaSets(got), want) {
		t.Errorf("expected current ReplicaSets %v, got %v", want, currentReplicaSets(got))
	}
}

func TestGetDeploymentHistory_ExcludesReplicaSetsNotOwnedByDeployment(t *testing.T) {
	t.Parallel()

	orphan := newReplicaSet("payments", "orphan", "api", "uid-api", "3")
	orphan.OwnerReferences = nil
	otherKind := newReplicaSet("payments", "other-kind", "api", "uid-api", "4")
	otherKind.OwnerReferences[0].Kind = "Rollout"

	got := getHistory(t,
		withRevision(newDeployment("payments", "api", 1, 1), "uid-api", "1"),
		newReplicaSet("payments", "api-1", "api", "uid-api", "1"),
		newReplicaSet("payments", "worker-1", "worker", "uid-worker", "1"),
		// A deleted and recreated deployment keeps its name but receives a new UID.
		newReplicaSet("payments", "api-recreated", "api", "uid-previous", "2"),
		newReplicaSet("web", "api-web", "api", "uid-api", "5"),
		orphan,
		otherKind,
	)

	if want := []string{"api-1"}; !reflect.DeepEqual(replicaSetNames(got), want) {
		t.Errorf("expected ReplicaSets %v, got %v", want, replicaSetNames(got))
	}
}

func TestGetDeploymentHistory_MatchesOwnerNameWhenDeploymentHasNoUID(t *testing.T) {
	t.Parallel()

	got := getHistory(t,
		withRevision(newDeployment("payments", "api", 1, 1), "", "1"),
		newReplicaSet("payments", "api-1", "api", "", "1"),
		newReplicaSet("payments", "worker-1", "worker", "", "1"),
	)

	if want := []string{"api-1"}; !reflect.DeepEqual(replicaSetNames(got), want) {
		t.Errorf("expected ReplicaSets %v, got %v", want, replicaSetNames(got))
	}
}

func TestGetDeploymentHistory_NoReplicaSetsReturnsNonNilRevisions(t *testing.T) {
	t.Parallel()

	got := getHistory(t, withRevision(newDeployment("payments", "api", 1, 0), "uid-api", "1"))

	want := models.DeploymentHistory{
		ClusterID:       testClusterID,
		Deployment:      "api",
		Namespace:       "payments",
		CurrentRevision: 1,
		Revisions:       []models.DeploymentRevision{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetDeploymentHistory_MissingAnnotationMarksNoRevisionCurrent(t *testing.T) {
	t.Parallel()

	deployment := newDeployment("payments", "api", 1, 1)
	deployment.UID = "uid-api"
	unannotated := newReplicaSet("payments", "api-unannotated", "api", "uid-api", "")
	unannotated.Annotations = nil

	got := getHistory(t, deployment, unannotated, newReplicaSet("payments", "api-1", "api", "uid-api", "1"))

	if got.CurrentRevision != 0 {
		t.Errorf("expected current revision 0, got %d", got.CurrentRevision)
	}
	if current := currentReplicaSets(got); len(current) != 0 {
		t.Errorf("expected no current ReplicaSet, got %v", current)
	}
}

func TestGetDeploymentHistory_MalformedAnnotationDoesNotHideValidRevisions(t *testing.T) {
	t.Parallel()

	got := getHistory(t,
		withRevision(newDeployment("payments", "api", 1, 1), "uid-api", "2"),
		newReplicaSet("payments", "api-bad", "api", "uid-api", "not-a-number"),
		newReplicaSet("payments", "api-2", "api", "uid-api", "2"),
	)

	if want := []string{"api-2"}; !reflect.DeepEqual(currentReplicaSets(got), want) {
		t.Errorf("expected current ReplicaSets %v, got %v", want, currentReplicaSets(got))
	}
}

func TestGetDeploymentHistory_PreservesKubernetesErrors(t *testing.T) {
	t.Parallel()

	replicaSets := appsv1.Resource("replicasets")
	tests := []struct {
		name    string
		err     error
		matches func(error) bool
	}{
		{"forbidden", apierrors.NewForbidden(replicaSets, "", errors.New("denied")), apierrors.IsForbidden},
		{"unavailable", apierrors.NewServiceUnavailable("unavailable"), apierrors.IsServiceUnavailable},
		{"server timeout", apierrors.NewServerTimeout(replicaSets, "list", 1), apierrors.IsServerTimeout},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := resources.NewDeploymentService(
				newDeploymentLister(t, newDeployment("payments", "api", 1, 1)),
				failingReplicaSetClient{err: tc.err},
				stubSyncer(true),
				testClusterID,
				testTimeout,
			)

			_, err := service.GetDeploymentHistory(t.Context(), "payments", "api")
			if !tc.matches(err) {
				t.Errorf("expected the %s error to be preserved, got %v", tc.name, err)
			}
		})
	}
}

func TestGetDeploymentHistory_BoundsUnresponsiveServer(t *testing.T) {
	t.Parallel()

	service := resources.NewDeploymentService(
		newDeploymentLister(t, newDeployment("payments", "api", 1, 1)),
		replicaSetClient{newUnresponsiveClientset(t)},
		stubSyncer(true),
		testClusterID,
		50*time.Millisecond,
	)
	// The parent deadline only stops a hung test; the service timeout must expire first.
	ctx, cancel := context.WithTimeout(t.Context(), testTimeout)
	defer cancel()

	_, err := service.GetDeploymentHistory(ctx, "payments", "api")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected context.DeadlineExceeded, got %v", err)
	}
	if ctx.Err() != nil {
		t.Error("expected the service timeout to expire before the caller's deadline")
	}
}

type recordingReplicaSetClient struct {
	opts metav1.ListOptions
}

func (c *recordingReplicaSetClient) List(
	_ context.Context, _ string, opts metav1.ListOptions,
) (*appsv1.ReplicaSetList, error) {
	c.opts = opts
	return &appsv1.ReplicaSetList{}, nil
}

func TestGetDeploymentHistory_BoundsAndFiltersReplicaSetList(t *testing.T) {
	t.Parallel()

	deploy := newDeployment("payments", "api", 1, 1)
	deploy.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"app": "api"}}
	recorder := &recordingReplicaSetClient{}
	service := resources.NewDeploymentService(
		newDeploymentLister(t, deploy),
		recorder,
		stubSyncer(true),
		testClusterID,
		testTimeout,
	)

	if _, err := service.GetDeploymentHistory(t.Context(), "payments", "api"); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if recorder.opts.Limit <= 0 {
		t.Errorf("expected positive Limit on ReplicaSet ListOptions, got %d", recorder.opts.Limit)
	}
	if recorder.opts.LabelSelector != "app=api" {
		t.Errorf("expected LabelSelector %q, got %q", "app=api", recorder.opts.LabelSelector)
	}
}
