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
	"k8s.io/apimachinery/pkg/labels"
	corev1listers "k8s.io/client-go/listers/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	podHealthHealthy   = "healthy"
	podHealthDegraded  = "degraded"
	podHealthUnhealthy = "unhealthy"
	podHealthUnknown   = "unknown"

	containerStateRunning    = "running"
	containerStateWaiting    = "waiting"
	containerStateTerminated = "terminated"
	containerStateUnknown    = "unknown"

	reasonCrashLoopBackOff           = "CrashLoopBackOff"
	reasonImagePullBackOff           = "ImagePullBackOff"
	reasonErrImagePull               = "ErrImagePull"
	reasonOOMKilled                  = "OOMKilled"
	reasonCreateContainerConfigError = "CreateContainerConfigError"
	reasonCreateContainerError       = "CreateContainerError"
	reasonRunContainerError          = "RunContainerError"
	reasonInvalidImageName           = "InvalidImageName"
)

// ErrPodNotFound is returned when a requested pod does not exist in the informer cache.
var ErrPodNotFound = errors.New("pod not found")

// PodService retrieves, normalises, and classifies Kubernetes pods from the informer cache.
type PodService struct {
	lister    corev1listers.PodLister
	syncer    CacheSyncer
	clusterID string
}

// NewPodService constructs a PodService backed by lister and syncer.
func NewPodService(lister corev1listers.PodLister, syncer CacheSyncer, clusterID string) *PodService {
	return &PodService{
		lister:    lister,
		syncer:    syncer,
		clusterID: clusterID,
	}
}

// ListPods returns pods from the informer cache matching query.Namespace, query.LabelSelector,
// and statusFilter (matched case-insensitively against health, phase, or status), sorted stably
// by (namespace, name) and paginated according to query.
// Returns ErrCacheNotSynced if the cache is not ready.
func (s *PodService) ListPods(
	_ context.Context,
	query models.ListQuery,
	statusFilter string,
) (models.ListResponse[models.Pod], error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.ListResponse[models.Pod]{}, fmt.Errorf("list pods: %w", ErrCacheNotSynced)
	}

	selector := query.LabelSelector
	if selector == nil {
		selector = labels.Everything()
	}

	var (
		pods []*corev1.Pod
		err  error
	)
	if query.Namespace != "" {
		pods, err = s.lister.Pods(query.Namespace).List(selector)
	} else {
		pods, err = s.lister.List(selector)
	}
	if err != nil {
		return models.ListResponse[models.Pod]{}, fmt.Errorf("list pods: %w", err)
	}

	items := make([]models.Pod, 0, len(pods))
	for _, pod := range pods {
		normalised := normalisePod(pod, s.clusterID)
		if statusFilter != "" && !matchesPodStatus(normalised, statusFilter) {
			continue
		}
		items = append(items, normalised)
	}

	slices.SortFunc(items, func(a, b models.Pod) int {
		if cmp := strings.Compare(a.Namespace, b.Namespace); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.Name, b.Name)
	})

	return models.Paginate(items, query, s.clusterID), nil
}

// GetPod returns a single normalised pod from the informer cache.
// Returns ErrCacheNotSynced if the cache is not ready, or ErrPodNotFound if the pod does not exist.
func (s *PodService) GetPod(_ context.Context, namespace, name string) (models.Pod, error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.Pod{}, fmt.Errorf("get pod: %w", ErrCacheNotSynced)
	}

	pod, err := s.lister.Pods(namespace).Get(name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return models.Pod{}, fmt.Errorf("get pod %s/%s: %w", namespace, name, ErrPodNotFound)
		}
		return models.Pod{}, fmt.Errorf("get pod %s/%s: %w", namespace, name, err)
	}

	return normalisePod(pod, s.clusterID), nil
}

func matchesPodStatus(pod models.Pod, filter string) bool {
	return strings.EqualFold(pod.Health, filter) ||
		strings.EqualFold(pod.Phase, filter) ||
		strings.EqualFold(pod.Status, filter)
}

func normalisePod(pod *corev1.Pod, clusterID string) models.Pod {
	containers, restarts := normaliseContainers(pod.Spec.Containers, pod.Status.ContainerStatuses)
	if containers == nil {
		containers = []models.PodContainer{}
	}
	initContainers, initRestarts := normaliseContainers(pod.Spec.InitContainers, pod.Status.InitContainerStatuses)
	if initContainers == nil {
		initContainers = []models.PodContainer{}
	}

	health, status := classifyPodHealth(pod)
	reason, message := extractPodReasonAndMessage(pod)

	lbls := make(map[string]string, len(pod.Labels))
	maps.Copy(lbls, pod.Labels)

	var createdAt *string
	if !pod.CreationTimestamp.IsZero() {
		ts := pod.CreationTimestamp.UTC().Format(time.RFC3339)
		createdAt = &ts
	}

	phase := string(pod.Status.Phase)
	if phase == "" {
		phase = string(corev1.PodUnknown)
	}

	return models.Pod{
		ClusterID:      clusterID,
		Name:           pod.Name,
		Namespace:      pod.Namespace,
		Phase:          phase,
		Status:         status,
		Health:         health,
		Reason:         reason,
		Message:        message,
		NodeName:       pod.Spec.NodeName,
		RestartCount:   restarts + initRestarts,
		Containers:     containers,
		InitContainers: initContainers,
		Labels:         lbls,
		CreatedAt:      createdAt,
	}
}

func normaliseContainers(
	specs []corev1.Container,
	statuses []corev1.ContainerStatus,
) ([]models.PodContainer, int32) {
	if len(specs) == 0 {
		return nil, 0
	}

	statusByName := make(map[string]corev1.ContainerStatus, len(statuses))
	for _, st := range statuses {
		statusByName[st.Name] = st
	}

	result := make([]models.PodContainer, 0, len(specs))
	var totalRestarts int32

	for _, spec := range specs {
		c := models.PodContainer{
			Name:  spec.Name,
			Image: spec.Image,
			State: containerStateUnknown,
			Resources: models.ContainerResources{
				Requests: extractResourceQuantities(spec.Resources.Requests),
				Limits:   extractResourceQuantities(spec.Resources.Limits),
			},
		}

		if st, ok := statusByName[spec.Name]; ok {
			c.Ready = st.Ready
			c.RestartCount = st.RestartCount
			totalRestarts += st.RestartCount
			c.State, c.StateReason, c.StateMessage, c.Termination = extractContainerState(st)
		}

		result = append(result, c)
	}

	return result, totalRestarts
}

func extractContainerState(
	st corev1.ContainerStatus,
) (state, reason, message string, termination *models.ContainerTermination) {
	switch {
	case st.State.Running != nil:
		state = containerStateRunning
	case st.State.Waiting != nil:
		state = containerStateWaiting
		reason = st.State.Waiting.Reason
		message = sanitiseContainerMessage(st.State.Waiting.Message)
	case st.State.Terminated != nil:
		state = containerStateTerminated
		reason = st.State.Terminated.Reason
		termination = normaliseTermination(st.State.Terminated)
		message = termination.Message
	default:
		state = containerStateUnknown
	}

	if termination == nil && st.LastTerminationState.Terminated != nil {
		termination = normaliseTermination(st.LastTerminationState.Terminated)
	}

	return state, reason, message, termination
}

func normaliseTermination(t *corev1.ContainerStateTerminated) *models.ContainerTermination {
	if t == nil {
		return nil
	}
	var finishedAt *string
	if !t.FinishedAt.IsZero() {
		ts := t.FinishedAt.UTC().Format(time.RFC3339)
		finishedAt = &ts
	}
	return &models.ContainerTermination{
		ExitCode:   t.ExitCode,
		Reason:     t.Reason,
		Message:    sanitiseContainerMessage(t.Message),
		FinishedAt: finishedAt,
	}
}

func extractResourceQuantities(list corev1.ResourceList) models.ResourceQuantities {
	return models.ResourceQuantities{
		CPU:    resourceQuantityString(list, corev1.ResourceCPU),
		Memory: resourceQuantityString(list, corev1.ResourceMemory),
	}
}

func classifyPodHealth(pod *corev1.Pod) (health, status string) {
	if reason := findCurrentUnhealthyReason(pod.Status.InitContainerStatuses); reason != "" {
		return podHealthUnhealthy, reason
	}
	if reason := findCurrentUnhealthyReason(pod.Status.ContainerStatuses); reason != "" {
		return podHealthUnhealthy, reason
	}

	if pod.Status.Phase == corev1.PodSucceeded {
		return podHealthHealthy, string(corev1.PodSucceeded)
	}

	if hasPastOOMKill(pod.Status.InitContainerStatuses, true) ||
		hasPastOOMKill(pod.Status.ContainerStatuses, false) {
		return podHealthUnhealthy, reasonOOMKilled
	}

	switch pod.Status.Phase {
	case corev1.PodRunning:
		if !isPodReadyConditionHealthy(pod.Status.Conditions) {
			return podHealthDegraded, string(corev1.PodRunning)
		}
		if len(pod.Status.ContainerStatuses) > 0 && allContainersReady(pod.Status.ContainerStatuses) {
			return podHealthHealthy, string(corev1.PodRunning)
		}
		if len(pod.Spec.Containers) == 0 {
			return podHealthHealthy, string(corev1.PodRunning)
		}
		return podHealthDegraded, string(corev1.PodRunning)
	case corev1.PodPending:
		return podHealthUnhealthy, string(corev1.PodPending)
	case corev1.PodFailed:
		return podHealthUnhealthy, string(corev1.PodFailed)
	default:
		return podHealthUnknown, string(corev1.PodUnknown)
	}
}

func findCurrentUnhealthyReason(statuses []corev1.ContainerStatus) string {
	for _, st := range statuses {
		if st.State.Waiting != nil && isUnhealthyWaitingReason(st.State.Waiting.Reason) {
			return st.State.Waiting.Reason
		}
		if t := st.State.Terminated; t != nil && t.ExitCode != 0 && t.Reason == reasonOOMKilled {
			return reasonOOMKilled
		}
	}
	return ""
}

func hasPastOOMKill(statuses []corev1.ContainerStatus, ignoreCompleted bool) bool {
	for _, st := range statuses {
		if ignoreCompleted && st.State.Terminated != nil && st.State.Terminated.ExitCode == 0 {
			continue
		}
		if st.LastTerminationState.Terminated != nil &&
			st.LastTerminationState.Terminated.Reason == reasonOOMKilled {
			return true
		}
	}
	return false
}

func isPodReadyConditionHealthy(conditions []corev1.PodCondition) bool {
	for _, c := range conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return true
}

func isUnhealthyWaitingReason(reason string) bool {
	switch reason {
	case reasonCrashLoopBackOff,
		reasonImagePullBackOff,
		reasonErrImagePull,
		reasonCreateContainerConfigError,
		reasonCreateContainerError,
		reasonRunContainerError,
		reasonInvalidImageName:
		return true
	default:
		return false
	}
}

func allContainersReady(statuses []corev1.ContainerStatus) bool {
	for _, st := range statuses {
		if !st.Ready {
			return false
		}
	}
	return true
}

// extractPodReasonAndMessage returns both values from one source so that a reason is never paired
// with an unrelated message. Pod status outranks the PodScheduled condition, which is used only
// for Pending pods. The returned message is sanitised.
func extractPodReasonAndMessage(pod *corev1.Pod) (reason, message string) {
	if pod.Status.Reason != "" || pod.Status.Message != "" {
		return pod.Status.Reason, sanitiseContainerMessage(pod.Status.Message)
	}
	if pod.Status.Phase != corev1.PodPending {
		return "", ""
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse {
			return c.Reason, sanitiseContainerMessage(c.Message)
		}
	}
	return "", ""
}
