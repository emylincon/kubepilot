package resources_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

type logRequest struct {
	namespace string
	name      string
	opts      corev1.PodLogOptions
}

// stubLogFetcher returns a fixed stream or error and records the requests it receives.
type stubLogFetcher struct {
	stream   io.ReadCloser
	err      error
	requests []logRequest
}

func (f *stubLogFetcher) GetLogs(
	_ context.Context, namespace, name string, opts *corev1.PodLogOptions,
) (io.ReadCloser, error) {
	f.requests = append(f.requests, logRequest{namespace, name, *opts})
	if f.err != nil {
		return nil, f.err
	}
	return f.stream, nil
}

// logFetcherFunc adapts a function to the fetcher interface for tests that need the context.
type logFetcherFunc func(ctx context.Context) (io.ReadCloser, error)

func (f logFetcherFunc) GetLogs(
	ctx context.Context, _, _ string, _ *corev1.PodLogOptions,
) (io.ReadCloser, error) {
	return f(ctx)
}

// trackedStream counts the bytes read from it and records whether it was closed.
type trackedStream struct {
	reader    io.Reader
	bytesRead int
	isClosed  bool
}

func (s *trackedStream) Read(p []byte) (int, error) {
	n, err := s.reader.Read(p)
	s.bytesRead += n
	return n, err
}

func (s *trackedStream) Close() error {
	s.isClosed = true
	return nil
}

// endlessReader never reaches EOF, so an unbounded read of it would not return.
type endlessReader struct{}

func (endlessReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

// stalledReader blocks until its context ends, like a stream from an unresponsive kubelet.
type stalledReader struct {
	done <-chan struct{}
	err  func() error
}

func (r stalledReader) Read([]byte) (int, error) {
	<-r.done
	return 0, r.err()
}

func logStream(content string) *trackedStream {
	return &trackedStream{reader: strings.NewReader(content)}
}

func podWithContainers(names ...string) *corev1.Pod {
	pod := newPod("payments", "api", corev1.PodRunning)
	for _, name := range names {
		pod.Spec.Containers = append(pod.Spec.Containers, corev1.Container{Name: name})
	}
	return pod
}

// podWithEveryContainerKind has one regular, one init and one ephemeral container.
func podWithEveryContainerKind() *corev1.Pod {
	pod := podWithContainers("app")
	pod.Spec.InitContainers = []corev1.Container{{Name: "migrate"}}
	pod.Spec.EphemeralContainers = []corev1.EphemeralContainer{{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{Name: "debugger"},
	}}
	return pod
}

// podInState has a single regular container named app in the given state.
func podInState(state corev1.ContainerState) *corev1.Pod {
	pod := podWithContainers("app")
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", State: state}}
	return pod
}

// podWithContainerStates sets the state of each container of podWithEveryContainerKind.
func podWithContainerStates(app, migrate, debugger corev1.ContainerState) *corev1.Pod {
	pod := podWithEveryContainerKind()
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", State: app}}
	pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "migrate", State: migrate}}
	pod.Status.EphemeralContainerStatuses = []corev1.ContainerStatus{{Name: "debugger", State: debugger}}
	return pod
}

func newPodLogsService(
	t *testing.T, fetcher resources.PodLogFetcher, pods ...*corev1.Pod,
) *resources.PodLogsService {
	t.Helper()
	return resources.NewPodLogsService(
		newPodLister(t, pods...), fetcher, stubSyncer(true), testClusterID, testTimeout,
	)
}

// onlyLogRequest returns the single request that reached the fetcher.
func onlyLogRequest(t *testing.T, fetcher *stubLogFetcher) logRequest {
	t.Helper()

	if len(fetcher.requests) != 1 {
		t.Fatalf("expected 1 log request, got %d", len(fetcher.requests))
	}
	return fetcher.requests[0]
}

func TestPodLogLimits(t *testing.T) {
	t.Parallel()

	if resources.DefaultLogTailLines != 200 {
		t.Errorf("expected 200 default tail lines, got %d", resources.DefaultLogTailLines)
	}
	if resources.MaxLogTailLines != 1000 {
		t.Errorf("expected at most 1000 tail lines, got %d", resources.MaxLogTailLines)
	}
	if resources.MaxLogBytes != 262144 {
		t.Errorf("expected at most 262144 log bytes, got %d", resources.MaxLogBytes)
	}
}

func TestGetPodLogs_ReturnsLogs(t *testing.T) {
	t.Parallel()

	const content = "starting\nready ✓\n"
	for _, isPrevious := range []bool{false, true} {
		stream := logStream(content)
		fetcher := &stubLogFetcher{stream: stream}
		service := newPodLogsService(t, fetcher, podWithContainers("app"))

		got, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{
			Container: "app",
			Previous:  isPrevious,
			TailLines: 50,
		})
		if err != nil {
			t.Fatalf("expected no error with previous=%t, got %v", isPrevious, err)
		}

		want := models.PodLogs{
			ClusterID:     testClusterID,
			Namespace:     "payments",
			Pod:           "api",
			Container:     "app",
			Previous:      isPrevious,
			Logs:          content,
			BytesReturned: len(content),
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("expected %#v, got %#v", want, got)
		}
		if !stream.isClosed {
			t.Errorf("expected the log stream to be closed with previous=%t", isPrevious)
		}
	}
}

func TestGetPodLogs_PassesOptionsToFetcher(t *testing.T) {
	t.Parallel()

	sinceSeconds := int64(60)
	fetcher := &stubLogFetcher{stream: logStream("")}
	service := newPodLogsService(t, fetcher, podWithContainers("app", "proxy"))

	_, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{
		Container:    "proxy",
		Previous:     true,
		TailLines:    50,
		SinceSeconds: &sinceSeconds,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	request := onlyLogRequest(t, fetcher)
	if request.namespace != "payments" || request.name != "api" {
		t.Errorf("expected logs of payments/api, got %s/%s", request.namespace, request.name)
	}
	if request.opts.Container != "proxy" {
		t.Errorf("expected container proxy, got %q", request.opts.Container)
	}
	if !request.opts.Previous {
		t.Error("expected previous logs to be requested")
	}
	if request.opts.Follow {
		t.Error("expected logs not to be followed")
	}
	if got := request.opts.TailLines; got == nil || *got != 50 {
		t.Errorf("expected 50 tail lines, got %v", got)
	}
	if got := request.opts.SinceSeconds; got == nil || *got != sinceSeconds {
		t.Errorf("expected since seconds %d, got %v", sinceSeconds, got)
	}
	// LimitBytes is optional, but a limit of MaxLogBytes or less would hide truncation.
	if got := request.opts.LimitBytes; got != nil && *got <= resources.MaxLogBytes {
		t.Errorf("expected a byte limit above %d so truncation is detectable, got %d", resources.MaxLogBytes, *got)
	}
}

func TestGetPodLogs_OmitsSinceSecondsByDefault(t *testing.T) {
	t.Parallel()

	fetcher := &stubLogFetcher{stream: logStream("")}
	service := newPodLogsService(t, fetcher, podWithContainers("app"))

	if _, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{}); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := onlyLogRequest(t, fetcher).opts.SinceSeconds; got != nil {
		t.Errorf("expected no since seconds, got %d", *got)
	}
}

func TestGetPodLogs_BoundsTailLines(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		tailLines int64
		want      int64
	}{
		{"unset uses default", 0, 200},
		{"minimum", 1, 1},
		{"maximum", 1000, 1000},
		{"above maximum is capped", 1001, 1000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fetcher := &stubLogFetcher{stream: logStream("")}
			service := newPodLogsService(t, fetcher, podWithContainers("app"))

			query := models.PodLogsQuery{TailLines: tc.tailLines}
			if _, err := service.GetPodLogs(t.Context(), "payments", "api", query); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got := onlyLogRequest(t, fetcher).opts.TailLines; got == nil || *got != tc.want {
				t.Errorf("expected %d tail lines, got %v", tc.want, got)
			}
		})
	}
}

func TestGetPodLogs_ResolvesContainer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		pod       *corev1.Pod
		container string
		want      string
	}{
		{"only container", podWithContainers("app"), "", "app"},
		{"only regular container beside other kinds", podWithEveryContainerKind(), "", "app"},
		{"named container of several", podWithContainers("app", "proxy"), "proxy", "proxy"},
		{"named init container", podWithEveryContainerKind(), "migrate", "migrate"},
		{"named ephemeral container", podWithEveryContainerKind(), "debugger", "debugger"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fetcher := &stubLogFetcher{stream: logStream("ready\n")}
			service := newPodLogsService(t, fetcher, tc.pod)

			got, err := service.GetPodLogs(
				t.Context(), "payments", "api", models.PodLogsQuery{Container: tc.container},
			)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got.Container != tc.want {
				t.Errorf("expected logs of container %q, got %q", tc.want, got.Container)
			}
			if requested := onlyLogRequest(t, fetcher).opts.Container; requested != tc.want {
				t.Errorf("expected container %q to be requested, got %q", tc.want, requested)
			}
		})
	}
}

func TestGetPodLogs_RejectsUnresolvableTarget(t *testing.T) {
	t.Parallel()

	initOnly := podWithContainers()
	initOnly.Spec.InitContainers = []corev1.Container{{Name: "migrate"}}

	tests := []struct {
		name      string
		pod       *corev1.Pod
		namespace string
		podName   string
		container string
		wantErr   error
	}{
		{"unknown pod", podWithContainers("app"), "payments", "missing", "", resources.ErrPodNotFound},
		{"pod in another namespace", podWithContainers("app"), "web", "api", "", resources.ErrPodNotFound},
		{"several containers", podWithContainers("app", "proxy"), "payments", "api", "", resources.ErrContainerRequired},
		{"no containers", podWithContainers(), "payments", "api", "", resources.ErrContainerRequired},
		{"only an init container", initOnly, "payments", "api", "", resources.ErrContainerRequired},
		{"unknown container", podWithEveryContainerKind(), "payments", "api", "missing", resources.ErrContainerNotFound},
		{"container name differs in case", podWithContainers("app"), "payments", "api", "App", resources.ErrContainerNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fetcher := &stubLogFetcher{stream: logStream("ready\n")}
			service := newPodLogsService(t, fetcher, tc.pod)

			_, err := service.GetPodLogs(
				t.Context(), tc.namespace, tc.podName, models.PodLogsQuery{Container: tc.container},
			)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("expected error %v, got %v", tc.wantErr, err)
			}
			if len(fetcher.requests) != 0 {
				t.Error("expected no logs to be requested")
			}
		})
	}
}

func TestGetPodLogs_BoundsBytes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		reader        io.Reader
		wantBytes     int
		wantTruncated bool
	}{
		{"empty", strings.NewReader(""), 0, false},
		{"one byte below limit", strings.NewReader(strings.Repeat("x", resources.MaxLogBytes-1)), resources.MaxLogBytes - 1, false},
		{"at limit", strings.NewReader(strings.Repeat("x", resources.MaxLogBytes)), resources.MaxLogBytes, false},
		{"one byte above limit", strings.NewReader(strings.Repeat("x", resources.MaxLogBytes+1)), resources.MaxLogBytes, true},
		{"endless stream", endlessReader{}, resources.MaxLogBytes, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			stream := &trackedStream{reader: tc.reader}
			service := newPodLogsService(t, &stubLogFetcher{stream: stream}, podWithContainers("app"))

			got, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(got.Logs) != tc.wantBytes {
				t.Errorf("expected %d bytes of logs, got %d", tc.wantBytes, len(got.Logs))
			}
			if got.BytesReturned != tc.wantBytes {
				t.Errorf("expected bytes returned %d, got %d", tc.wantBytes, got.BytesReturned)
			}
			if got.Truncated != tc.wantTruncated {
				t.Errorf("expected truncated %t, got %t", tc.wantTruncated, got.Truncated)
			}
			if stream.bytesRead > resources.MaxLogScanBytes {
				t.Errorf("expected at most %d bytes to be read, got %d", resources.MaxLogScanBytes, stream.bytesRead)
			}
			if !stream.isClosed {
				t.Error("expected the log stream to be closed")
			}
		})
	}
}

func TestGetPodLogs_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	fetcher := &stubLogFetcher{stream: logStream("ready\n")}
	lister := newPodLister(t, podWithContainers("app"))
	service := resources.NewPodLogsService(lister, fetcher, stubSyncer(false), testClusterID, testTimeout)

	// A pod missing from an unsynced cache may still exist, so it must not be reported as not found.
	for _, name := range []string{"api", "missing"} {
		_, err := service.GetPodLogs(t.Context(), "payments", name, models.PodLogsQuery{})
		if !errors.Is(err, resources.ErrCacheNotSynced) {
			t.Errorf("expected ErrCacheNotSynced for %q, got %v", name, err)
		}
	}
	if len(fetcher.requests) != 0 {
		t.Error("expected no logs to be requested from an unsynced cache")
	}
}

func TestGetPodLogs_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	lister := failingPodLister{err: apierrors.NewServiceUnavailable("unavailable")}
	service := resources.NewPodLogsService(lister, &stubLogFetcher{}, stubSyncer(true), testClusterID, testTimeout)

	_, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{})
	if !apierrors.IsServiceUnavailable(err) {
		t.Errorf("expected the lister error to be preserved, got %v", err)
	}
	if errors.Is(err, resources.ErrPodNotFound) {
		t.Error("expected a lister failure not to be reported as a missing pod")
	}
}

func TestGetPodLogs_ClassifiesFetchErrors(t *testing.T) {
	t.Parallel()

	waiting := corev1.ContainerState{
		Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"},
	}
	running := corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}

	pods := schema.GroupResource{Resource: "pods"}
	// creating, pullFailed and noPrevious match responses confirmed on Kind v1.37.0.
	creating := apierrors.NewBadRequest(`container "app" in pod "api" is waiting to start: ContainerCreating`)
	pullFailed := apierrors.NewBadRequest(
		`container "app" in pod "api" is waiting to start: trying and failing to pull image`,
	)
	noPrevious := apierrors.NewBadRequest(`previous terminated container "app" in pod "api" not found`)
	unrelated := apierrors.NewBadRequest("invalid log options")
	notFound := apierrors.NewNotFound(pods, "api")
	nodeNotFound := apierrors.NewNotFound(schema.GroupResource{Resource: "nodes"}, "node-1")
	relayedNotFound := apierrors.NewGenericServerResponse(
		http.StatusNotFound, "", schema.GroupResource{Resource: "pods/log"}, "api",
		`pod "api" does not exist`, 0, false,
	)
	unstructuredNotFound := apierrors.NewGenericServerResponse(
		http.StatusNotFound, "get", pods, "api", "404 page not found", 0, true,
	)
	forbidden := apierrors.NewForbidden(pods, "api", errors.New("denied"))

	tests := []struct {
		name       string
		pod        *corev1.Pod
		container  string
		isPrevious bool
		err        error
		// wantErr is nil when the fetch error itself must be preserved.
		wantErr error
	}{
		{"current while creating", podInState(waiting), "app", false, creating, resources.ErrContainerNotStarted},
		{
			"current while image pull backs off",
			podInState(corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff"}}),
			"app", false, pullFailed, resources.ErrContainerNotStarted,
		},
		{"current with waiting default container", podInState(waiting), "", false, creating, resources.ErrContainerNotStarted},
		{
			"current with waiting init container", podWithContainerStates(running, waiting, running), "migrate", false,
			apierrors.NewBadRequest(`container "migrate" in pod "api" is waiting to start: PodInitializing`),
			resources.ErrContainerNotStarted,
		},
		{
			"current with waiting ephemeral container", podWithContainerStates(running, running, waiting), "debugger", false,
			apierrors.NewBadRequest(`container "debugger" in pod "api" is waiting to start: ContainerCreating`),
			resources.ErrContainerNotStarted,
		},
		{"current with only other containers waiting", podWithContainerStates(running, waiting, waiting), "app", false, unrelated, nil},
		{"current with unrelated bad request while waiting", podInState(waiting), "app", false, unrelated, nil},
		{"current with waiting message while running", podInState(running), "app", false, creating, resources.ErrContainerNotStarted},
		{"current with waiting message and no status", podWithContainers("app"), "app", false, creating, resources.ErrContainerNotStarted},
		{"current with node not found", podInState(running), "app", false, nodeNotFound, nil},
		{"current with relayed kubelet not found", podInState(running), "app", false, relayedNotFound, nil},
		{"current with unstructured not found", podInState(running), "app", false, unstructuredNotFound, nil},
		{"current with bad request while running", podInState(running), "app", false, unrelated, nil},
		{"current with bad request and no status", podWithContainers("app"), "app", false, unrelated, nil},
		{"current with not found", podInState(running), "app", false, notFound, resources.ErrPodNotFound},
		{"current with not found while waiting", podInState(waiting), "app", false, notFound, resources.ErrPodNotFound},
		{"current with forbidden while waiting", podInState(waiting), "app", false, forbidden, nil},

		{"previous with no previous container", podInState(running), "app", true, noPrevious, resources.ErrPreviousLogsUnavailable},
		{"previous with no previous container while waiting", podInState(waiting), "app", true, noPrevious, resources.ErrPreviousLogsUnavailable},
		{"previous with unrelated bad request", podInState(running), "app", true, unrelated, nil},
		{"previous with unrelated bad request while waiting", podInState(waiting), "app", true, unrelated, nil},
		{"previous with waiting message while waiting", podInState(waiting), "app", true, creating, nil},
		{"previous with node not found", podInState(running), "app", true, nodeNotFound, nil},
		{"previous with relayed kubelet not found", podInState(running), "app", true, relayedNotFound, nil},
		{"previous with unstructured not found", podInState(running), "app", true, unstructuredNotFound, nil},
		{"previous with not found", podInState(running), "app", true, notFound, resources.ErrPodNotFound},
		{"previous with forbidden", podInState(running), "app", true, forbidden, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := newPodLogsService(t, &stubLogFetcher{err: tc.err}, tc.pod)
			_, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{
				Container: tc.container,
				Previous:  tc.isPrevious,
			})

			wantErr := tc.wantErr
			if wantErr == nil {
				wantErr = tc.err
			}
			if !errors.Is(err, wantErr) {
				t.Errorf("expected error %v, got %v", wantErr, err)
			}
			for _, sentinel := range []error{
				resources.ErrContainerNotStarted,
				resources.ErrPreviousLogsUnavailable,
				resources.ErrPodNotFound,
			} {
				if !errors.Is(wantErr, sentinel) && errors.Is(err, sentinel) {
					t.Errorf("expected error not to match %v, got %v", sentinel, err)
				}
			}
		})
	}
}

func TestGetPodLogs_PreservesReadErrors(t *testing.T) {
	t.Parallel()

	errRead := errors.New("connection reset")
	stream := &trackedStream{reader: io.MultiReader(strings.NewReader("partial"), failingReader{errRead})}
	service := newPodLogsService(t, &stubLogFetcher{stream: stream}, podWithContainers("app"))

	got, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{})
	if !errors.Is(err, errRead) {
		t.Errorf("expected the read error to be preserved, got %v", err)
	}
	if got.Logs != "" {
		t.Errorf("expected no partial logs, got %q", got.Logs)
	}
	if !stream.isClosed {
		t.Error("expected the log stream to be closed after a read error")
	}
}

func TestGetPodLogs_EnforcesTimeout(t *testing.T) {
	t.Parallel()

	const timeout = 5 * time.Second
	tests := []struct {
		name    string
		fetcher logFetcherFunc
	}{
		{"while opening the stream", func(ctx context.Context) (io.ReadCloser, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}},
		{"while reading the stream", func(ctx context.Context) (io.ReadCloser, error) {
			return io.NopCloser(stalledReader{done: ctx.Done(), err: ctx.Err}), nil
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// The bubble's fake clock makes the timeout elapse without a real wait.
			synctest.Test(t, func(t *testing.T) {
				lister := newPodLister(t, podWithContainers("app"))
				service := resources.NewPodLogsService(lister, tc.fetcher, stubSyncer(true), testClusterID, timeout)

				start := time.Now()
				_, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{})
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("expected DeadlineExceeded, got %v", err)
				}
				if elapsed := time.Since(start); elapsed != timeout {
					t.Errorf("expected the request to end after %s, got %s", timeout, elapsed)
				}
			})
		})
	}
}

func TestGetPodLogs_ZeroTimeoutSetsNoDeadline(t *testing.T) {
	t.Parallel()

	fetcher := logFetcherFunc(func(ctx context.Context) (io.ReadCloser, error) {
		if _, hasDeadline := ctx.Deadline(); hasDeadline {
			t.Error("expected no deadline for a zero timeout")
		}
		return logStream("ready\n"), ctx.Err()
	})
	lister := newPodLister(t, podWithContainers("app"))
	service := resources.NewPodLogsService(lister, fetcher, stubSyncer(true), testClusterID, 0)

	if _, err := service.GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{}); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestGetPodLogs_PropagatesCallerCancellation(t *testing.T) {
	t.Parallel()

	fetcher := logFetcherFunc(func(ctx context.Context) (io.ReadCloser, error) {
		return logStream("ready\n"), ctx.Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := newPodLogsService(t, fetcher, podWithContainers("app")).
		GetPodLogs(ctx, "payments", "api", models.PodLogsQuery{})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected Canceled, got %v", err)
	}
}

func TestGetPodLogs_TruncationPreservesNewestLines(t *testing.T) {
	t.Parallel()

	oldPrefix := strings.Repeat("old-log-line\n", resources.MaxLogBytes/len("old-log-line\n")+10)
	crashLine := "FATAL: database connection refused\n"
	fetcher := &stubLogFetcher{stream: logStream(oldPrefix + crashLine)}

	got, err := newPodLogsService(t, fetcher, podWithContainers("app")).
		GetPodLogs(t.Context(), "payments", "api", models.PodLogsQuery{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !got.Truncated {
		t.Error("expected truncated to be true")
	}
	if !strings.HasSuffix(got.Logs, crashLine) {
		t.Errorf("expected truncated logs to preserve newest line %q", crashLine)
	}
	if got.BytesReturned != len(got.Logs) || got.BytesReturned > resources.MaxLogBytes {
		t.Errorf("unexpected bytes_returned %d (len=%d, max=%d)", got.BytesReturned, len(got.Logs), resources.MaxLogBytes)
	}
}
