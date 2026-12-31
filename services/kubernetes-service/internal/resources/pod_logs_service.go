package resources

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	// DefaultLogTailLines is the default number of trailing log lines returned when tail_lines is omitted.
	DefaultLogTailLines = 200
	// MaxLogTailLines is the maximum number of trailing log lines allowed per request.
	MaxLogTailLines = 1000
	// MaxLogBytes is the maximum number of log bytes returned per request (256 KiB).
	MaxLogBytes = 256 * 1024
	// MaxLogScanBytes is the maximum number of bytes read from the Kubernetes log stream
	// when retaining the trailing MaxLogBytes of output (4 MiB).
	MaxLogScanBytes = 4 * 1024 * 1024
	// MaxLogSinceSeconds is the maximum relative duration allowed for since_seconds (1 year).
	// Bounding it prevents nanosecond time.Duration overflow in kubelet.
	MaxLogSinceSeconds = 365 * 24 * 60 * 60

	// previousLogsUnavailableMessage is the kubelet/API-server 400 message fragment returned
	// when previous=true is requested for a container with no previous terminated instance.
	// Kubernetes does not expose a structured reason for this case (confirmed on Kind v1.37.0).
	previousLogsUnavailableMessage = "previous terminated container"

	// containerWaitingMessage is the kubelet/API-server 400 message fragment returned
	// when current logs are requested for a container that is waiting to start.
	// Kubernetes does not expose a structured reason for this case (confirmed on Kind
	// v1.37.0 for ContainerCreating, ImagePullBackOff and PodInitializing responses).
	containerWaitingMessage = "is waiting to start"
)

var (
	// ErrContainerRequired is returned when a multi-container pod is queried without specifying a container.
	ErrContainerRequired = errors.New("container name is required")
	// ErrContainerNotFound is returned when the requested container does not exist on the pod.
	ErrContainerNotFound = errors.New("container not found")
	// ErrContainerNotStarted is returned when current logs are requested for a container that is waiting to start.
	ErrContainerNotStarted = errors.New("container has not started")
	// ErrPreviousLogsUnavailable is returned when previous=true is requested but no previous container logs exist.
	ErrPreviousLogsUnavailable = errors.New("previous container logs unavailable")
)

// PodLogFetcher opens a log stream for a single container in a Kubernetes pod.
type PodLogFetcher interface {
	GetLogs(ctx context.Context, namespace, name string, opts *corev1.PodLogOptions) (io.ReadCloser, error)
}

// PodLogsService retrieves bounded container logs on demand with timeout enforcement.
type PodLogsService struct {
	podLister corev1listers.PodLister
	fetcher   PodLogFetcher
	syncer    CacheSyncer
	clusterID string
	timeout   time.Duration
}

// NewPodLogsService constructs a PodLogsService backed by podLister, fetcher, and syncer.
func NewPodLogsService(
	podLister corev1listers.PodLister,
	fetcher PodLogFetcher,
	syncer CacheSyncer,
	clusterID string,
	timeout time.Duration,
) *PodLogsService {
	return &PodLogsService{
		podLister: podLister,
		fetcher:   fetcher,
		syncer:    syncer,
		clusterID: clusterID,
		timeout:   timeout,
	}
}

// GetPodLogs retrieves bounded logs for a single container in namespace/name.
// It validates pod and container existence against the informer cache, enforces tail_lines and
// byte limits, and applies the configured request timeout.
func (s *PodLogsService) GetPodLogs(
	ctx context.Context,
	namespace, name string,
	query models.PodLogsQuery,
) (models.PodLogs, error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.PodLogs{}, fmt.Errorf("get pod logs: %w", ErrCacheNotSynced)
	}

	pod, err := s.podLister.Pods(namespace).Get(name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return models.PodLogs{}, fmt.Errorf("get pod logs %s/%s: %w", namespace, name, ErrPodNotFound)
		}
		return models.PodLogs{}, fmt.Errorf("get pod logs %s/%s: %w", namespace, name, err)
	}

	container, err := resolvePodContainer(pod, query.Container)
	if err != nil {
		return models.PodLogs{}, fmt.Errorf("get pod logs %s/%s: %w", namespace, name, err)
	}

	tailLines := query.TailLines
	if tailLines <= 0 {
		tailLines = DefaultLogTailLines
	} else if tailLines > MaxLogTailLines {
		tailLines = MaxLogTailLines
	}

	// Cap upstream log transfer at MaxLogScanBytes while keeping the trailing MaxLogBytes
	// so the newest (most relevant for crash diagnosis) log lines are preserved.
	limitBytes := int64(MaxLogScanBytes)
	logOpts := &corev1.PodLogOptions{
		Container:    container,
		Previous:     query.Previous,
		TailLines:    &tailLines,
		SinceSeconds: query.SinceSeconds,
		LimitBytes:   &limitBytes,
	}

	if s.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.timeout)
		defer cancel()
	}

	stream, err := s.fetcher.GetLogs(ctx, namespace, name, logOpts)
	if err != nil {
		return models.PodLogs{}, fmt.Errorf("get pod logs %s/%s: %w", namespace, name, classifyLogFetchError(query.Previous, err))
	}
	defer func() {
		_ = stream.Close()
	}()

	data, truncated, err := readTrailingBytes(stream, MaxLogBytes, MaxLogScanBytes)
	if err != nil {
		return models.PodLogs{}, fmt.Errorf("read pod logs %s/%s: %w", namespace, name, err)
	}

	return models.PodLogs{
		ClusterID:     s.clusterID,
		Namespace:     namespace,
		Pod:           name,
		Container:     container,
		Previous:      query.Previous,
		Logs:          string(data),
		Truncated:     truncated,
		BytesReturned: len(data),
	}, nil
}

// readTrailingBytes reads at most maxScan bytes from r and returns at most maxKeep trailing bytes.
// When more than maxKeep bytes are read, truncated is true and any leading partial UTF-8 sequence
// is trimmed so the returned slice starts on a valid rune boundary.
func readTrailingBytes(r io.Reader, maxKeep, maxScan int) ([]byte, bool, error) {
	limited := io.LimitReader(r, int64(maxScan))
	buf := make([]byte, maxKeep)
	var (
		totalRead int
		writePos  int
		chunk     = make([]byte, 32*1024)
	)
	for {
		n, err := limited.Read(chunk)
		if n > 0 {
			totalRead += n
			src := chunk[:n]
			if len(src) >= maxKeep {
				copy(buf, src[len(src)-maxKeep:])
				writePos = 0
			} else {
				first := min(len(src), maxKeep-writePos)
				copy(buf[writePos:], src[:first])
				if rem := len(src) - first; rem > 0 {
					copy(buf, src[first:])
				}
				writePos = (writePos + len(src)) % maxKeep
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, err
		}
	}

	if totalRead <= maxKeep {
		return buf[:totalRead], false, nil
	}

	out := make([]byte, maxKeep)
	copy(out, buf[writePos:])
	copy(out[maxKeep-writePos:], buf[:writePos])

	// Drop any leading UTF-8 continuation bytes left by cutting mid-rune.
	for len(out) > 0 && !utf8.RuneStart(out[0]) {
		out = out[1:]
	}
	return out, true, nil
}

func resolvePodContainer(pod *corev1.Pod, requested string) (string, error) {
	if requested == "" {
		if len(pod.Spec.Containers) == 1 {
			return pod.Spec.Containers[0].Name, nil
		}
		return "", ErrContainerRequired
	}

	for _, c := range pod.Spec.Containers {
		if c.Name == requested {
			return requested, nil
		}
	}
	for _, c := range pod.Spec.InitContainers {
		if c.Name == requested {
			return requested, nil
		}
	}
	for _, c := range pod.Spec.EphemeralContainers {
		if c.Name == requested {
			return requested, nil
		}
	}
	return "", ErrContainerNotFound
}

// classifyLogFetchError maps a GetLogs failure to a sentinel error where Kubernetes
// gives enough information to identify the cause. All other errors are returned
// unchanged for kubernetes.MapError.
func classifyLogFetchError(previous bool, err error) error {
	if isPodNotFoundError(err) {
		return ErrPodNotFound
	}
	if apierrors.IsBadRequest(err) {
		if previous && isPreviousLogsUnavailableError(err) {
			return ErrPreviousLogsUnavailable
		}
		if !previous && isContainerWaitingError(err) {
			return ErrContainerNotStarted
		}
	}
	return err
}

// isPodNotFoundError reports whether err is the API server's own pod lookup failure,
// for example when the pod was deleted after the informer cache lookup. Other 404s
// do not mean the pod is gone: a missing node reports kind "nodes", kubelet 404s
// relayed by the API server report kind "pods/log", and client-go adds an
// UnexpectedServerResponse cause when the 404 body is not a Status.
func isPodNotFoundError(err error) bool {
	var status apierrors.APIStatus
	if !apierrors.IsNotFound(err) || !errors.As(err, &status) {
		return false
	}
	details := status.Status().Details
	return details != nil && details.Kind == "pods" &&
		!apierrors.HasStatusCause(err, metav1.CauseTypeUnexpectedServerResponse)
}

func isPreviousLogsUnavailableError(err error) bool {
	return strings.Contains(err.Error(), previousLogsUnavailableMessage)
}

func isContainerWaitingError(err error) bool {
	return strings.Contains(err.Error(), containerWaitingMessage)
}
