package resources_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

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

// failingPodLister returns err from every read, whichever lister method the service uses.
type failingPodLister struct {
	err error
}

func (l failingPodLister) List(labels.Selector) ([]*corev1.Pod, error) { return nil, l.err }

func (l failingPodLister) Pods(string) corev1listers.PodNamespaceLister {
	return failingPodNamespaceLister(l)
}

type failingPodNamespaceLister struct {
	err error
}

func (l failingPodNamespaceLister) List(labels.Selector) ([]*corev1.Pod, error) { return nil, l.err }

func (l failingPodNamespaceLister) Get(string) (*corev1.Pod, error) { return nil, l.err }

func newPodLister(t *testing.T, pods ...*corev1.Pod) corev1listers.PodLister {
	t.Helper()

	indexer := cache.NewIndexer(
		cache.MetaNamespaceKeyFunc,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	for _, pod := range pods {
		if err := indexer.Add(pod); err != nil {
			t.Fatalf("failed to add pod %s/%s: %v", pod.Namespace, pod.Name, err)
		}
	}
	return corev1listers.NewPodLister(indexer)
}

func newPodService(t *testing.T, pods ...*corev1.Pod) *resources.PodService {
	t.Helper()
	return resources.NewPodService(newPodLister(t, pods...), stubSyncer(true), testClusterID)
}

// newPod returns a pod whose spec declares one container for each status.
func newPod(namespace, name string, phase corev1.PodPhase, statuses ...corev1.ContainerStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec:       corev1.PodSpec{Containers: containersFor(statuses)},
		Status:     corev1.PodStatus{Phase: phase, ContainerStatuses: statuses},
	}
}

func withInitContainers(pod *corev1.Pod, statuses ...corev1.ContainerStatus) *corev1.Pod {
	pod.Spec.InitContainers = containersFor(statuses)
	pod.Status.InitContainerStatuses = statuses
	return pod
}

func withLabels(pod *corev1.Pod, podLabels map[string]string) *corev1.Pod {
	pod.Labels = podLabels
	return pod
}

func containersFor(statuses []corev1.ContainerStatus) []corev1.Container {
	containers := make([]corev1.Container, 0, len(statuses))
	for _, status := range statuses {
		containers = append(containers, corev1.Container{Name: status.Name, Image: status.Image})
	}
	return containers
}

func runningContainer(name string, isReady bool) corev1.ContainerStatus {
	return corev1.ContainerStatus{
		Name:  name,
		Ready: isReady,
		State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
	}
}

func waitingContainer(name, reason string) corev1.ContainerStatus {
	return corev1.ContainerStatus{
		Name:  name,
		State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason}},
	}
}

func terminatedContainer(name, reason string, exitCode int32) corev1.ContainerStatus {
	return corev1.ContainerStatus{Name: name, State: terminatedState(reason, exitCode)}
}

func terminatedState(reason string, exitCode int32) corev1.ContainerState {
	return corev1.ContainerState{
		Terminated: &corev1.ContainerStateTerminated{Reason: reason, ExitCode: exitCode},
	}
}

func withLastTermination(status corev1.ContainerStatus, reason string, exitCode int32) corev1.ContainerStatus {
	status.LastTerminationState = terminatedState(reason, exitCode)
	return status
}

func podKey(pod models.Pod) string { return pod.Namespace + "/" + pod.Name }

// getPod returns pod as normalised by a service that holds it.
func getPod(t *testing.T, pod *corev1.Pod) models.Pod {
	t.Helper()

	got, err := newPodService(t, pod).GetPod(t.Context(), pod.Namespace, pod.Name)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return got
}

// listWithStatus adapts ListPods to the signature collectPages expects.
func listWithStatus(
	service *resources.PodService, status string,
) func(context.Context, models.ListQuery) (models.ListResponse[models.Pod], error) {
	return func(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Pod], error) {
		return service.ListPods(ctx, query, status)
	}
}

func TestGetPod_ClassifiesHealth(t *testing.T) {
	t.Parallel()

	const namespace, name = "payments", "api"
	ready := runningContainer("app", true)
	notReady := runningContainer("app", false)
	completedInit := terminatedContainer("init", "Completed", 0)
	completedInit.Ready = true

	tests := []struct {
		name       string
		pod        *corev1.Pod
		wantHealth string
		wantStatus string
	}{
		{"running and ready", newPod(namespace, name, corev1.PodRunning, ready), "healthy", "Running"},
		{
			"running with completed init container",
			withInitContainers(newPod(namespace, name, corev1.PodRunning, ready), completedInit),
			"healthy", "Running",
		},
		{
			"recovered from an ordinary error",
			newPod(namespace, name, corev1.PodRunning, withLastTermination(ready, "Error", 1)),
			"healthy", "Running",
		},
		{
			"exit code 137 without OOMKilled reason",
			newPod(namespace, name, corev1.PodRunning, withLastTermination(ready, "Error", 137)),
			"healthy", "Running",
		},
		{
			"succeeded",
			newPod(namespace, name, corev1.PodSucceeded, terminatedContainer("app", "Completed", 0)),
			"healthy", "Succeeded",
		},

		{"no container ready", newPod(namespace, name, corev1.PodRunning, notReady), "degraded", "Running"},
		{
			"one of two containers ready",
			newPod(namespace, name, corev1.PodRunning, runningContainer("sidecar", true), notReady),
			"degraded", "Running",
		},

		{
			"crash loop",
			newPod(namespace, name, corev1.PodRunning, waitingContainer("app", "CrashLoopBackOff")),
			"unhealthy", "CrashLoopBackOff",
		},
		{
			"crash loop beside a ready container",
			newPod(namespace, name, corev1.PodRunning,
				runningContainer("sidecar", true), waitingContainer("app", "CrashLoopBackOff")),
			"unhealthy", "CrashLoopBackOff",
		},
		{
			"image pull back-off outranks pending",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "ImagePullBackOff")),
			"unhealthy", "ImagePullBackOff",
		},
		{
			"image pull error",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "ErrImagePull")),
			"unhealthy", "ErrImagePull",
		},
		{
			"invalid image name",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "InvalidImageName")),
			"unhealthy", "InvalidImageName",
		},
		{
			"container config error",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "CreateContainerConfigError")),
			"unhealthy", "CreateContainerConfigError",
		},
		{
			"create container error",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "CreateContainerError")),
			"unhealthy", "CreateContainerError",
		},
		{
			"run container error",
			newPod(namespace, name, corev1.PodRunning, waitingContainer("app", "RunContainerError")),
			"unhealthy", "RunContainerError",
		},
		{
			"currently OOM killed",
			newPod(namespace, name, corev1.PodRunning, terminatedContainer("app", "OOMKilled", 137)),
			"unhealthy", "OOMKilled",
		},
		{
			"restarted after OOM kill",
			newPod(namespace, name, corev1.PodRunning, withLastTermination(ready, "OOMKilled", 137)),
			"unhealthy", "OOMKilled",
		},

		{
			"init container crash loop",
			withInitContainers(
				newPod(namespace, name, corev1.PodPending, waitingContainer("app", "PodInitializing")),
				waitingContainer("init", "CrashLoopBackOff"),
			),
			"unhealthy", "CrashLoopBackOff",
		},
		{
			"init container image pull back-off",
			withInitContainers(
				newPod(namespace, name, corev1.PodPending, waitingContainer("app", "PodInitializing")),
				waitingContainer("init", "ImagePullBackOff"),
			),
			"unhealthy", "ImagePullBackOff",
		},
		{
			"init container OOM killed",
			withInitContainers(
				newPod(namespace, name, corev1.PodPending, waitingContainer("app", "PodInitializing")),
				terminatedContainer("init", "OOMKilled", 137),
			),
			"unhealthy", "OOMKilled",
		},

		{"pending without container statuses", newPod(namespace, name, corev1.PodPending), "unhealthy", "Pending"},
		{
			"pending while creating containers",
			newPod(namespace, name, corev1.PodPending, waitingContainer("app", "ContainerCreating")),
			"unhealthy", "Pending",
		},
		{"failed without container statuses", newPod(namespace, name, corev1.PodFailed), "unhealthy", "Failed"},
		{
			"failed after OOM kill",
			newPod(namespace, name, corev1.PodFailed, terminatedContainer("app", "OOMKilled", 137)),
			"unhealthy", "OOMKilled",
		},

		{"unknown phase", newPod(namespace, name, corev1.PodUnknown), "unknown", "Unknown"},
		{"empty phase", newPod(namespace, name, ""), "unknown", "Unknown"},
		{
			"active crash loop takes precedence over past OOM kill in earlier container",
			newPod(
				namespace,
				name,
				corev1.PodRunning,
				withLastTermination(runningContainer("sidecar", true), "OOMKilled", 137),
				waitingContainer("app", "CrashLoopBackOff"),
			),
			"unhealthy", "CrashLoopBackOff",
		},
		{
			"completed init container with past OOM kill does not hide healthy running pod",
			withInitContainers(
				newPod(namespace, name, corev1.PodRunning, runningContainer("app", true)),
				withLastTermination(terminatedContainer("init", "Completed", 0), "OOMKilled", 137),
			),
			"healthy", "Running",
		},
		{
			"succeeded pod after earlier OOM retry is healthy",
			newPod(
				namespace,
				name,
				corev1.PodSucceeded,
				withLastTermination(terminatedContainer("job", "Completed", 0), "OOMKilled", 137),
			),
			"healthy", "Succeeded",
		},
		{
			"completed init container with current OOMKilled termination at exit code 0",
			withInitContainers(
				newPod(namespace, name, corev1.PodRunning, runningContainer("app", true)),
				terminatedContainer("init", "OOMKilled", 0),
			),
			"healthy", "Running",
		},
		{
			"succeeded pod with current OOMKilled termination at exit code 0",
			newPod(namespace, name, corev1.PodSucceeded, terminatedContainer("job", "OOMKilled", 0)),
			"healthy", "Succeeded",
		},
		{
			"running pod with PodReady condition false is degraded",
			func() *corev1.Pod {
				p := newPod(namespace, name, corev1.PodRunning, runningContainer("app", true))
				p.Status.Conditions = []corev1.PodCondition{
					{Type: corev1.PodReady, Status: corev1.ConditionFalse},
				}
				return p
			}(),
			"degraded", "Running",
		},
		{
			"running pod with PodReady condition unknown is degraded",
			func() *corev1.Pod {
				p := newPod(namespace, name, corev1.PodRunning, runningContainer("app", true))
				p.Status.Conditions = []corev1.PodCondition{
					{Type: corev1.PodReady, Status: corev1.ConditionUnknown},
				}
				return p
			}(),
			"degraded", "Running",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := getPod(t, tc.pod)
			if got.Health != tc.wantHealth {
				t.Errorf("expected health %q, got %q", tc.wantHealth, got.Health)
			}
			if got.Status != tc.wantStatus {
				t.Errorf("expected status %q, got %q", tc.wantStatus, got.Status)
			}
		})
	}
}

func TestGetPod_CrashLoopKeepsOOMKilledTermination(t *testing.T) {
	t.Parallel()

	crashing := withLastTermination(waitingContainer("app", "CrashLoopBackOff"), "OOMKilled", 137)
	got := getPod(t, newPod("payments", "api", corev1.PodRunning, crashing))

	if got.Health != "unhealthy" {
		t.Errorf("expected health unhealthy, got %q", got.Health)
	}
	if len(got.Containers) != 1 {
		t.Fatalf("expected 1 container, got %d", len(got.Containers))
	}
	container := got.Containers[0]
	if container.StateReason != "CrashLoopBackOff" {
		t.Errorf("expected state reason CrashLoopBackOff, got %q", container.StateReason)
	}
	want := &models.ContainerTermination{ExitCode: 137, Reason: "OOMKilled"}
	if !reflect.DeepEqual(container.Termination, want) {
		t.Errorf("expected termination %#v, got %#v", want, container.Termination)
	}
}

func TestGetPod_NormalisesPod(t *testing.T) {
	t.Parallel()

	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Namespace:         "payments",
			Name:              "api",
			Labels:            map[string]string{"app": "api"},
			CreationTimestamp: createdAt,
		},
		Spec: corev1.PodSpec{
			NodeName:       "worker",
			InitContainers: []corev1.Container{{Name: "migrate", Image: "migrate:1.0"}},
			Containers: []corev1.Container{
				{
					Name:  "app",
					Image: "api:1.0",
					Resources: corev1.ResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("250m"),
							corev1.ResourceMemory: resource.MustParse("128Mi"),
						},
						Limits: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("1"),
							corev1.ResourceMemory: resource.MustParse("256Mi"),
						},
					},
				},
				{Name: "proxy", Image: "proxy:1.0"},
			},
		},
		Status: corev1.PodStatus{
			Phase: corev1.PodRunning,
			InitContainerStatuses: []corev1.ContainerStatus{{
				Name:  "migrate",
				Image: "migrate:1.0",
				Ready: true,
				State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
			}},
			// The order differs from the spec, so statuses must be matched by container name.
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name:         "proxy",
					Image:        "proxy:1.0",
					Ready:        true,
					RestartCount: 1,
					State:        corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
				},
				{
					Name:         "app",
					Image:        "api:1.0",
					RestartCount: 4,
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
						Reason:  "CrashLoopBackOff",
						Message: "back-off restarting failed container",
					}},
					LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
						ExitCode:   1,
						Reason:     "Error",
						Message:    "startup failed",
						FinishedAt: createdAt,
					}},
				},
			},
		},
	}

	timestamp := createdAtUTC
	want := models.Pod{
		ClusterID:    testClusterID,
		Name:         "api",
		Namespace:    "payments",
		Phase:        "Running",
		Status:       "CrashLoopBackOff",
		Health:       "unhealthy",
		NodeName:     "worker",
		RestartCount: 5,
		Containers: []models.PodContainer{
			{
				Name:         "app",
				Image:        "api:1.0",
				RestartCount: 4,
				State:        "waiting",
				StateReason:  "CrashLoopBackOff",
				StateMessage: "back-off restarting failed container",
				Termination: &models.ContainerTermination{
					ExitCode:   1,
					Reason:     "Error",
					Message:    "startup failed",
					FinishedAt: &timestamp,
				},
				Resources: models.ContainerResources{
					Requests: models.ResourceQuantities{CPU: "250m", Memory: "128Mi"},
					Limits:   models.ResourceQuantities{CPU: "1", Memory: "256Mi"},
				},
			},
			{Name: "proxy", Image: "proxy:1.0", Ready: true, RestartCount: 1, State: "running"},
		},
		InitContainers: []models.PodContainer{
			{Name: "migrate", Image: "migrate:1.0", Ready: true, State: "running"},
		},
		Labels:    map[string]string{"app": "api"},
		CreatedAt: &timestamp,
	}
	if got := getPod(t, pod); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestGetPod_NormalisesContainerState(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		status          corev1.ContainerStatus
		wantState       string
		wantTermination *models.ContainerTermination
	}{
		{"running", runningContainer("app", true), "running", nil},
		{"waiting", waitingContainer("app", "ContainerCreating"), "waiting", nil},
		{
			"terminated",
			terminatedContainer("app", "Error", 2),
			"terminated", &models.ContainerTermination{ExitCode: 2, Reason: "Error"},
		},
		{
			"current termination outranks the previous one",
			withLastTermination(terminatedContainer("app", "Error", 2), "Error", 1),
			"terminated", &models.ContainerTermination{ExitCode: 2, Reason: "Error"},
		},
		{
			"running after a termination",
			withLastTermination(runningContainer("app", true), "Error", 1),
			"running", &models.ContainerTermination{ExitCode: 1, Reason: "Error"},
		},
		{"no state reported", corev1.ContainerStatus{Name: "app"}, "unknown", nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := getPod(t, newPod("payments", "api", corev1.PodRunning, tc.status))
			if len(got.Containers) != 1 {
				t.Fatalf("expected 1 container, got %d", len(got.Containers))
			}
			if got.Containers[0].State != tc.wantState {
				t.Errorf("expected state %q, got %q", tc.wantState, got.Containers[0].State)
			}
			if !reflect.DeepEqual(got.Containers[0].Termination, tc.wantTermination) {
				t.Errorf("expected termination %#v, got %#v", tc.wantTermination, got.Containers[0].Termination)
			}
		})
	}
}

func TestGetPod_ListsDeclaredContainersWithoutStatuses(t *testing.T) {
	t.Parallel()

	// An unscheduled pod has no container statuses, but its spec still describes its containers.
	pod := newPod("payments", "api", corev1.PodPending)
	pod.Spec.Containers = []corev1.Container{{Name: "app", Image: "api:1.0"}}

	want := []models.PodContainer{{Name: "app", Image: "api:1.0", State: "unknown"}}
	if got := getPod(t, pod); !reflect.DeepEqual(got.Containers, want) {
		t.Errorf("expected containers %#v, got %#v", want, got.Containers)
	}
}

func TestGetPod_MissingFieldsUseEmptyValues(t *testing.T) {
	t.Parallel()

	got := getPod(t, newPod("payments", "bare", corev1.PodPending))

	if got.Labels == nil || len(got.Labels) != 0 {
		t.Errorf("expected empty non-nil labels, got %#v", got.Labels)
	}
	if got.Containers == nil || len(got.Containers) != 0 {
		t.Errorf("expected empty non-nil containers, got %#v", got.Containers)
	}
	if got.InitContainers == nil || len(got.InitContainers) != 0 {
		t.Errorf("expected empty non-nil init containers, got %#v", got.InitContainers)
	}
	if got.CreatedAt != nil {
		t.Errorf("expected nil created_at, got %q", *got.CreatedAt)
	}
}

func TestGetPod_DoesNotExposeEnvironmentOrAnnotations(t *testing.T) {
	t.Parallel()

	const sensitiveValue = "hunter2"
	pod := newPod("payments", "api", corev1.PodRunning, runningContainer("app", true))
	pod.Annotations = map[string]string{"config": sensitiveValue}
	pod.Spec.Containers[0].Env = []corev1.EnvVar{{Name: "PASSWORD", Value: sensitiveValue}}

	body, err := json.Marshal(getPod(t, pod))
	if err != nil {
		t.Fatalf("failed to marshal pod: %v", err)
	}
	if strings.Contains(string(body), sensitiveValue) {
		t.Errorf("expected environment and annotation values to be omitted, got %s", body)
	}
}

func TestGetPod_DoesNotShareLabelsWithCache(t *testing.T) {
	t.Parallel()

	pod := withLabels(newPod("payments", "api", corev1.PodRunning), map[string]string{"app": "api"})
	got := getPod(t, pod)
	got.Labels["app"] = "changed"

	if pod.Labels["app"] != "api" {
		t.Error("expected changes to a returned pod not to reach the informer cache")
	}
}

func TestGetPod_MissingPodReturnsErrPodNotFound(t *testing.T) {
	t.Parallel()

	service := newPodService(t, newPod("payments", "api", corev1.PodRunning))
	tests := []struct {
		name      string
		namespace string
		podName   string
	}{
		{"unknown name", "payments", "missing"},
		{"same name in another namespace", "web", "api"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := service.GetPod(t.Context(), tc.namespace, tc.podName); !errors.Is(err, resources.ErrPodNotFound) {
				t.Errorf("expected ErrPodNotFound, got %v", err)
			}
		})
	}
}

func TestListPods_EmptyCacheReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	resp, err := newPodService(t).ListPods(t.Context(), listQuery(t, "", 50), "")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Pod]{
		Items:     []models.Pod{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListPods_FiltersAndPaginatesInNamespaceNameOrder(t *testing.T) {
	t.Parallel()

	api := map[string]string{"app": "api"}
	ready := runningContainer("app", true)
	service := newPodService(t,
		withLabels(newPod("web", "a", corev1.PodRunning, ready), api),
		newPod("payments", "c", corev1.PodPending),
		withLabels(newPod("payments", "b", corev1.PodRunning, waitingContainer("app", "CrashLoopBackOff")), api),
		newPod("web", "d", corev1.PodRunning, runningContainer("app", false)),
		withLabels(newPod("payments", "a", corev1.PodRunning, ready), api),
	)

	tests := []struct {
		name      string
		namespace string
		selector  string
		status    string
		want      [][]string
	}{
		{"all pods", "", "", "", [][]string{{"payments/a", "payments/b"}, {"payments/c", "web/a"}, {"web/d"}}},
		{"namespace", "payments", "", "", [][]string{{"payments/a", "payments/b"}, {"payments/c"}}},
		{"unknown namespace", "missing", "", "", [][]string{{}}},
		{"label selector", "", "app=api", "", [][]string{{"payments/a", "payments/b"}, {"web/a"}}},
		{"status matches health", "", "", "unhealthy", [][]string{{"payments/b", "payments/c"}}},
		{"status matches phase", "", "", "Running", [][]string{{"payments/a", "payments/b"}, {"web/a", "web/d"}}},
		{"status matches status", "", "", "CrashLoopBackOff", [][]string{{"payments/b"}}},
		{"status ignores case", "", "", "crashloopbackoff", [][]string{{"payments/b"}}},
		{"status needs a whole match", "", "", "health", [][]string{{}}},
		{"combined filters", "payments", "app=api", "healthy", [][]string{{"payments/a"}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			query := listQuery(t, tc.selector, 2)
			query.Namespace = tc.namespace

			got := collectPages(t, query, listWithStatus(service, tc.status), podKey)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListPods_NilSelectorMatchesEveryPod(t *testing.T) {
	t.Parallel()

	service := newPodService(t, newPod("payments", "api", corev1.PodRunning))

	resp, err := service.ListPods(t.Context(), models.ListQuery{Limit: 50}, "")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Errorf("expected 1 pod, got %d", len(resp.Items))
	}
}

func TestPodService_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	// A partially filled cache must not be served as if it were complete.
	lister := newPodLister(t, newPod("payments", "partial", corev1.PodRunning))
	service := resources.NewPodService(lister, stubSyncer(false), testClusterID)

	resp, err := service.ListPods(t.Context(), listQuery(t, "", 50), "")
	if !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Errorf("expected ErrCacheNotSynced from ListPods, got %v", err)
	}
	if len(resp.Items) != 0 {
		t.Errorf("expected no pods from an unsynced cache, got %d", len(resp.Items))
	}

	// A pod missing from an unsynced cache may still exist, so it must not be reported as not found.
	for _, name := range []string{"partial", "missing"} {
		if _, err := service.GetPod(t.Context(), "payments", name); !errors.Is(err, resources.ErrCacheNotSynced) {
			t.Errorf("expected ErrCacheNotSynced from GetPod for %q, got %v", name, err)
		}
	}
}

func TestPodService_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	lister := failingPodLister{err: apierrors.NewServiceUnavailable("unavailable")}
	service := resources.NewPodService(lister, stubSyncer(true), testClusterID)

	for _, namespace := range []string{"", "payments"} {
		query := listQuery(t, "", 50)
		query.Namespace = namespace
		if _, err := service.ListPods(t.Context(), query, ""); !apierrors.IsServiceUnavailable(err) {
			t.Errorf("expected ListPods to preserve the lister error for namespace %q, got %v", namespace, err)
		}
	}

	_, err := service.GetPod(t.Context(), "payments", "api")
	if !apierrors.IsServiceUnavailable(err) {
		t.Errorf("expected GetPod to preserve the lister error, got %v", err)
	}
	if errors.Is(err, resources.ErrPodNotFound) {
		t.Error("expected a lister failure not to be reported as a missing pod")
	}
}

func TestPodService_WithWatcherManager(t *testing.T) {
	t.Parallel()

	clientset := fake.NewClientset(newPod("payments", "api", corev1.PodRunning, runningContainer("app", true)))
	manager, err := watchers.NewManager(clientset, 0, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("failed to create watcher manager: %v", err)
	}
	service := resources.NewPodService(manager.Pods(), manager, testClusterID)

	if _, err := service.GetPod(t.Context(), "payments", "api"); !errors.Is(err, resources.ErrCacheNotSynced) {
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

	got, err := service.GetPod(t.Context(), "payments", "api")
	if err != nil {
		t.Fatalf("expected no error after cache sync, got %v", err)
	}
	if podKey(got) != "payments/api" || got.Health != "healthy" {
		t.Errorf("expected healthy pod payments/api, got %s with health %q", podKey(got), got.Health)
	}
}
