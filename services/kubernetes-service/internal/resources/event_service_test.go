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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes/fake"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/watchers"
)

// failingEventLister returns err from every read, whichever lister method the service uses.
type failingEventLister struct {
	err error
}

func (l failingEventLister) List(labels.Selector) ([]*corev1.Event, error) { return nil, l.err }

func (l failingEventLister) Events(string) corev1listers.EventNamespaceLister {
	return failingEventNamespaceLister(l)
}

type failingEventNamespaceLister struct {
	err error
}

func (l failingEventNamespaceLister) List(labels.Selector) ([]*corev1.Event, error) {
	return nil, l.err
}

func (l failingEventNamespaceLister) Get(string) (*corev1.Event, error) { return nil, l.err }

func newEventLister(t *testing.T, events ...*corev1.Event) corev1listers.EventLister {
	t.Helper()

	indexer := cache.NewIndexer(
		cache.MetaNamespaceKeyFunc,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	for _, event := range events {
		if err := indexer.Add(event); err != nil {
			t.Fatalf("failed to add event %s/%s: %v", event.Namespace, event.Name, err)
		}
	}
	return corev1listers.NewEventLister(indexer)
}

func newEventService(t *testing.T, events ...*corev1.Event) *resources.EventService {
	t.Helper()
	return resources.NewEventService(newEventLister(t, events...), stubSyncer(true), testClusterID)
}

// newEvent returns a Normal event about a pod. It has no timestamps.
func newEvent(namespace, name string) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: namespace, Name: name},
		Type:           corev1.EventTypeNormal,
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api", Namespace: namespace},
	}
}

// newEventSeenAt returns an event last seen the given number of minutes after createdAt.
func newEventSeenAt(namespace, name string, minutes int) *corev1.Event {
	event := newEvent(namespace, name)
	event.LastTimestamp = metav1.NewTime(minutesAfterCreation(minutes))
	return event
}

func minutesAfterCreation(minutes int) time.Time {
	return createdAt.Add(time.Duration(minutes) * time.Minute)
}

func eventKey(event models.Event) string { return event.Namespace + "/" + event.Name }

// listSingleEvent returns event as normalised by a service that holds only that event.
func listSingleEvent(t *testing.T, event *corev1.Event) models.Event {
	t.Helper()

	resp, err := newEventService(t, event).ListEvents(t.Context(), listQuery(t, "", 50), models.EventFilter{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Fatalf("expected 1 event, got %d", len(resp.Items))
	}
	return resp.Items[0]
}

// listWithEventFilter adapts ListEvents to the signature collectPages expects.
func listWithEventFilter(
	service *resources.EventService, filter models.EventFilter,
) func(context.Context, models.ListQuery) (models.ListResponse[models.Event], error) {
	return func(ctx context.Context, query models.ListQuery) (models.ListResponse[models.Event], error) {
		return service.ListEvents(ctx, query, filter)
	}
}

func assertTimestamp(t *testing.T, field string, got *string, want string) {
	t.Helper()

	switch {
	case got == nil && want != "":
		t.Errorf("expected %s %q, got nil", field, want)
	case got != nil && *got != want:
		t.Errorf("expected %s %q, got %q", field, want, *got)
	}
}

func TestListEvents_NormalisesEvent(t *testing.T) {
	t.Parallel()

	event := &corev1.Event{
		ObjectMeta: metav1.ObjectMeta{Namespace: "payments", Name: "api.17a"},
		Type:       corev1.EventTypeWarning,
		Reason:     "BackOff",
		Message:    "Back-off restarting failed container",
		Count:      7,
		// createdAt is not in UTC, so this also checks the conversion.
		FirstTimestamp: createdAt,
		LastTimestamp:  metav1.NewTime(minutesAfterCreation(5)),
		InvolvedObject: corev1.ObjectReference{
			Kind:       "Pod",
			Name:       "api",
			Namespace:  "payments",
			UID:        "pod-uid",
			APIVersion: "v1",
			FieldPath:  "spec.containers{app}",
		},
		Source: corev1.EventSource{Component: "kubelet", Host: "worker"},
	}

	first, last := createdAtUTC, "2026-01-02T03:09:05Z"
	want := models.Event{
		ClusterID:      testClusterID,
		Name:           "api.17a",
		Namespace:      "payments",
		Type:           "Warning",
		Reason:         "BackOff",
		Message:        "Back-off restarting failed container",
		Count:          7,
		FirstTimestamp: &first,
		LastTimestamp:  &last,
		InvolvedObject: models.EventInvolvedObject{
			Kind:       "Pod",
			Name:       "api",
			Namespace:  "payments",
			UID:        "pod-uid",
			APIVersion: "v1",
			FieldPath:  "spec.containers{app}",
		},
		Source: models.EventSource{Component: "kubelet", Host: "worker"},
	}
	if got := listSingleEvent(t, event); !reflect.DeepEqual(got, want) {
		t.Errorf("expected %#v, got %#v", want, got)
	}
}

func TestListEvents_ResolvesCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		count  int32
		series *corev1.EventSeries
		want   int32
	}{
		{"count", 3, nil, 3},
		{"count outranks series", 3, &corev1.EventSeries{Count: 9}, 3},
		{"series when count is zero", 0, &corev1.EventSeries{Count: 9}, 9},
		{"series when count is negative", -1, &corev1.EventSeries{Count: 9}, 9},
		{"one when nothing is reported", 0, nil, 1},
		{"one when series count is zero", 0, &corev1.EventSeries{}, 1},
		{"one when series count is negative", 0, &corev1.EventSeries{Count: -1}, 1},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			event := newEvent("payments", "api")
			event.Count = tc.count
			event.Series = tc.series

			if got := listSingleEvent(t, event).Count; got != tc.want {
				t.Errorf("expected count %d, got %d", tc.want, got)
			}
		})
	}
}

func TestListEvents_ResolvesTimestamps(t *testing.T) {
	t.Parallel()

	const (
		createdUTC   = createdAtUTC
		eventTimeUTC = "2026-01-02T03:05:05Z"
		firstUTC     = "2026-01-02T03:06:05Z"
		seriesUTC    = "2026-01-02T03:07:05Z"
		lastUTC      = "2026-01-02T03:08:05Z"
	)
	eventTime := metav1.NewMicroTime(minutesAfterCreation(1))
	firstTimestamp := metav1.NewTime(minutesAfterCreation(2))
	series := &corev1.EventSeries{Count: 2, LastObservedTime: metav1.NewMicroTime(minutesAfterCreation(3))}
	lastTimestamp := metav1.NewTime(minutesAfterCreation(4))

	// An empty wantFirst or wantLast means that the timestamp is omitted.
	tests := []struct {
		name      string
		event     corev1.Event
		wantFirst string
		wantLast  string
	}{
		{
			"explicit timestamps outrank every fallback",
			corev1.Event{
				ObjectMeta:     metav1.ObjectMeta{CreationTimestamp: createdAt},
				EventTime:      eventTime,
				FirstTimestamp: firstTimestamp,
				Series:         series,
				LastTimestamp:  lastTimestamp,
			},
			firstUTC, lastUTC,
		},
		{
			"series outranks event time for the last timestamp only",
			corev1.Event{
				ObjectMeta: metav1.ObjectMeta{CreationTimestamp: createdAt},
				EventTime:  eventTime,
				Series:     series,
			},
			eventTimeUTC, seriesUTC,
		},
		{
			"event time outranks creation",
			corev1.Event{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: createdAt}, EventTime: eventTime},
			eventTimeUTC, eventTimeUTC,
		},
		{
			"series without an observed time is skipped",
			corev1.Event{
				ObjectMeta: metav1.ObjectMeta{CreationTimestamp: createdAt},
				EventTime:  eventTime,
				Series:     &corev1.EventSeries{Count: 2},
			},
			eventTimeUTC, eventTimeUTC,
		},
		{
			"creation is the final fallback",
			corev1.Event{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: createdAt}},
			createdUTC, createdUTC,
		},
		{
			"first timestamp outranks creation for the last timestamp",
			corev1.Event{
				ObjectMeta:     metav1.ObjectMeta{CreationTimestamp: createdAt},
				FirstTimestamp: firstTimestamp,
			},
			firstUTC, firstUTC,
		},
		{
			"first timestamp outranks event time for the last timestamp",
			corev1.Event{
				ObjectMeta:     metav1.ObjectMeta{CreationTimestamp: createdAt},
				EventTime:      eventTime,
				FirstTimestamp: firstTimestamp,
			},
			firstUTC, firstUTC,
		},
		{"no timestamps", corev1.Event{}, "", ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			event := tc.event.DeepCopy()
			event.Namespace, event.Name = "payments", "api"

			got := listSingleEvent(t, event)
			assertTimestamp(t, "first_timestamp", got.FirstTimestamp, tc.wantFirst)
			assertTimestamp(t, "last_timestamp", got.LastTimestamp, tc.wantLast)
		})
	}
}

func TestListEvents_ResolvesSource(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		source     corev1.EventSource
		controller string
		instance   string
		want       models.EventSource
	}{
		{
			"source outranks reporting fields",
			corev1.EventSource{Component: "kubelet", Host: "worker"}, "controller", "instance",
			models.EventSource{Component: "kubelet", Host: "worker"},
		},
		{
			"reporting fields replace an empty source",
			corev1.EventSource{}, "controller", "instance",
			models.EventSource{Component: "controller", Host: "instance"},
		},
		{
			"only the host falls back",
			corev1.EventSource{Component: "kubelet"}, "controller", "instance",
			models.EventSource{Component: "kubelet", Host: "instance"},
		},
		{
			"only the component falls back",
			corev1.EventSource{Host: "worker"}, "controller", "instance",
			models.EventSource{Component: "controller", Host: "worker"},
		},
		{"no source reported", corev1.EventSource{}, "", "", models.EventSource{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			event := newEvent("payments", "api")
			event.Source = tc.source
			event.ReportingController = tc.controller
			event.ReportingInstance = tc.instance

			if got := listSingleEvent(t, event).Source; got != tc.want {
				t.Errorf("expected source %#v, got %#v", tc.want, got)
			}
		})
	}
}

func TestListEvents_EmptyCacheReturnsNonNilItems(t *testing.T) {
	t.Parallel()

	resp, err := newEventService(t).ListEvents(t.Context(), listQuery(t, "", 50), models.EventFilter{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	want := models.ListResponse[models.Event]{
		Items:     []models.Event{},
		Limit:     50,
		ClusterID: testClusterID,
	}
	if !reflect.DeepEqual(resp, want) {
		t.Errorf("expected %#v, got %#v", want, resp)
	}
}

func TestListEvents_OrdersMostRecentFirst(t *testing.T) {
	t.Parallel()

	// The effective timestamp decides the order, whichever field it comes from.
	fromSeries := newEvent("payments", "from-series")
	fromSeries.Series = &corev1.EventSeries{Count: 2, LastObservedTime: metav1.NewMicroTime(minutesAfterCreation(40))}
	fromEventTime := newEvent("payments", "from-event-time")
	fromEventTime.EventTime = metav1.NewMicroTime(minutesAfterCreation(20))
	fromCreation := newEvent("payments", "from-creation")
	fromCreation.CreationTimestamp = createdAt

	// This event has the latest local clock time but is older than from-last-timestamp.
	otherZone := newEvent("payments", "other-zone")
	otherZone.LastTimestamp = metav1.NewTime(
		minutesAfterCreation(10).In(time.FixedZone("UTC+9", 9*60*60)),
	)

	service := newEventService(t,
		newEvent("web", "a-untimed"),
		fromCreation,
		newEventSeenAt("web", "tied-a", 5),
		otherZone,
		newEvent("payments", "z-untimed"),
		newEventSeenAt("payments", "tied-b", 5),
		fromEventTime,
		newEventSeenAt("payments", "from-last-timestamp", 30),
		newEvent("payments", "a-untimed"),
		fromSeries,
		newEventSeenAt("payments", "tied-a", 5),
	)

	got := collectPages(
		t, listQuery(t, "", 4), listWithEventFilter(service, models.EventFilter{}), eventKey,
	)
	want := [][]string{
		{"payments/from-series", "payments/from-last-timestamp", "payments/from-event-time", "payments/other-zone"},
		{"payments/tied-a", "payments/tied-b", "web/tied-a", "payments/from-creation"},
		{"payments/a-untimed", "payments/z-untimed", "web/a-untimed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected pages %v, got %v", want, got)
	}
}

func TestListEvents_FiltersAndPaginates(t *testing.T) {
	t.Parallel()

	// Names a to e run from the most recent event to the oldest.
	podWarning := newEventSeenAt("payments", "a", 5)
	podWarning.Type = corev1.EventTypeWarning
	podWarning.Labels = map[string]string{"team": "core"}
	podNormal := newEventSeenAt("payments", "b", 4)
	deployment := newEventSeenAt("payments", "c", 3)
	deployment.InvolvedObject.Kind = "Deployment"
	deployment.Labels = map[string]string{"team": "core"}
	webPod := newEventSeenAt("web", "d", 2)
	webPod.Type = corev1.EventTypeWarning
	otherPod := newEventSeenAt("web", "e", 1)
	otherPod.InvolvedObject.Name = "api-worker"
	service := newEventService(t, otherPod, deployment, podWarning, webPod, podNormal)

	tests := []struct {
		name      string
		namespace string
		selector  string
		filter    models.EventFilter
		want      [][]string
	}{
		{
			"no filters", "", "", models.EventFilter{},
			[][]string{{"payments/a", "payments/b"}, {"payments/c", "web/d"}, {"web/e"}},
		},
		{"namespace", "payments", "", models.EventFilter{}, [][]string{{"payments/a", "payments/b"}, {"payments/c"}}},
		{"unknown namespace", "missing", "", models.EventFilter{}, [][]string{{}}},
		{"label selector", "", "team=core", models.EventFilter{}, [][]string{{"payments/a", "payments/c"}}},
		{"kind", "", "", models.EventFilter{InvolvedKind: "Deployment"}, [][]string{{"payments/c"}}},
		{"kind ignores case", "", "", models.EventFilter{InvolvedKind: "dEPLOYMENT"}, [][]string{{"payments/c"}}},
		{"kind needs a whole match", "", "", models.EventFilter{InvolvedKind: "Deploy"}, [][]string{{}}},
		{
			"name needs a whole match", "", "", models.EventFilter{InvolvedName: "api"},
			[][]string{{"payments/a", "payments/b"}, {"payments/c", "web/d"}},
		},
		{"name is case-sensitive", "", "", models.EventFilter{InvolvedName: "API"}, [][]string{{}}},
		{"name does not match the event name", "", "", models.EventFilter{InvolvedName: "a"}, [][]string{{}}},
		{"warning", "", "", models.EventFilter{Type: "Warning"}, [][]string{{"payments/a", "web/d"}}},
		{"normal", "", "", models.EventFilter{Type: "Normal"}, [][]string{{"payments/b", "payments/c"}, {"web/e"}}},
		{
			"combined filters", "payments", "team=core",
			models.EventFilter{InvolvedKind: "Pod", InvolvedName: "api", Type: "Warning"},
			[][]string{{"payments/a"}},
		},
		{
			"combined filters without a common match", "", "",
			models.EventFilter{InvolvedKind: "Deployment", Type: "Warning"},
			[][]string{{}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			query := listQuery(t, tc.selector, 2)
			query.Namespace = tc.namespace

			got := collectPages(t, query, listWithEventFilter(service, tc.filter), eventKey)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected pages %v, got %v", tc.want, got)
			}
		})
	}
}

func TestListEvents_OffsetPastEndReturnsEmptyLastPage(t *testing.T) {
	t.Parallel()

	// Events expire, so a cursor can point past the end of the remaining results.
	query := listQuery(t, "", 2)
	query.Offset = 5

	resp, err := newEventService(t, newEvent("payments", "api")).ListEvents(t.Context(), query, models.EventFilter{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if resp.Items == nil || len(resp.Items) != 0 {
		t.Errorf("expected empty non-nil items, got %#v", resp.Items)
	}
	if resp.NextCursor != "" {
		t.Errorf("expected no next cursor, got %q", resp.NextCursor)
	}
}

func TestListEvents_NilSelectorMatchesEveryEvent(t *testing.T) {
	t.Parallel()

	service := newEventService(t, newEvent("payments", "api"))

	for _, namespace := range []string{"", "payments"} {
		query := models.ListQuery{Namespace: namespace, Limit: 50}
		resp, err := service.ListEvents(t.Context(), query, models.EventFilter{})
		if err != nil {
			t.Fatalf("expected no error for namespace %q, got %v", namespace, err)
		}
		if len(resp.Items) != 1 {
			t.Errorf("expected 1 event for namespace %q, got %d", namespace, len(resp.Items))
		}
	}
}

func TestListEvents_UnsyncedCacheReturnsErrCacheNotSynced(t *testing.T) {
	t.Parallel()

	// A partially filled cache must not be served as if it were complete.
	lister := newEventLister(t, newEvent("payments", "partial"))
	service := resources.NewEventService(lister, stubSyncer(false), testClusterID)

	resp, err := service.ListEvents(t.Context(), listQuery(t, "", 50), models.EventFilter{})
	if !errors.Is(err, resources.ErrCacheNotSynced) {
		t.Errorf("expected ErrCacheNotSynced, got %v", err)
	}
	if len(resp.Items) != 0 {
		t.Errorf("expected no events from an unsynced cache, got %d", len(resp.Items))
	}
}

func TestListEvents_NilSyncerServesCache(t *testing.T) {
	t.Parallel()

	service := resources.NewEventService(newEventLister(t, newEvent("payments", "api")), nil, testClusterID)

	resp, err := service.ListEvents(t.Context(), listQuery(t, "", 50), models.EventFilter{})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(resp.Items) != 1 {
		t.Errorf("expected 1 event, got %d", len(resp.Items))
	}
}

func TestListEvents_PreservesListerErrors(t *testing.T) {
	t.Parallel()

	lister := failingEventLister{err: apierrors.NewServiceUnavailable("unavailable")}
	service := resources.NewEventService(lister, stubSyncer(true), testClusterID)

	for _, namespace := range []string{"", "payments"} {
		query := listQuery(t, "", 50)
		query.Namespace = namespace
		_, err := service.ListEvents(t.Context(), query, models.EventFilter{})
		if !apierrors.IsServiceUnavailable(err) {
			t.Errorf("expected the lister error to be preserved for namespace %q, got %v", namespace, err)
		}
	}
}

func TestEventService_WithWatcherManager(t *testing.T) {
	t.Parallel()

	clientset := fake.NewClientset(newEventSeenAt("payments", "api", 0))
	manager, err := watchers.NewManager(clientset, 0, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("failed to create watcher manager: %v", err)
	}
	service := resources.NewEventService(manager.Events(), manager, testClusterID)
	query := listQuery(t, "", 50)

	if _, err := service.ListEvents(t.Context(), query, models.EventFilter{}); !errors.Is(err, resources.ErrCacheNotSynced) {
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

	got := collectPages(t, query, listWithEventFilter(service, models.EventFilter{}), eventKey)
	if want := [][]string{{"payments/api"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("expected pages %v after cache sync, got %v", want, got)
	}
}
