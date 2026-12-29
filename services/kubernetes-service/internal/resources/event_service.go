package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	corev1listers "k8s.io/client-go/listers/core/v1"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// EventService retrieves and normalises Kubernetes events from the informer cache.
type EventService struct {
	lister    corev1listers.EventLister
	syncer    CacheSyncer
	clusterID string
}

// NewEventService constructs an EventService backed by lister and syncer.
func NewEventService(lister corev1listers.EventLister, syncer CacheSyncer, clusterID string) *EventService {
	return &EventService{
		lister:    lister,
		syncer:    syncer,
		clusterID: clusterID,
	}
}

type sortableEvent struct {
	event    models.Event
	sortTime time.Time
	hasTime  bool
}

// ListEvents returns events from the informer cache matching query and filter, sorted
// most-recent-first with deterministic (namespace, name) tie-breakers, and paginated according to
// query. Returns ErrCacheNotSynced if the cache is not ready.
func (s *EventService) ListEvents(
	_ context.Context,
	query models.ListQuery,
	filter models.EventFilter,
) (models.ListResponse[models.Event], error) {
	if s.syncer != nil && !s.syncer.HasSynced() {
		return models.ListResponse[models.Event]{}, fmt.Errorf("list events: %w", ErrCacheNotSynced)
	}

	selector := query.LabelSelector
	if selector == nil {
		selector = labels.Everything()
	}

	var (
		events []*corev1.Event
		err    error
	)
	if query.Namespace != "" {
		events, err = s.lister.Events(query.Namespace).List(selector)
	} else {
		events, err = s.lister.List(selector)
	}
	if err != nil {
		return models.ListResponse[models.Event]{}, fmt.Errorf("list events: %w", err)
	}

	sortable := make([]sortableEvent, 0, len(events))
	for _, ev := range events {
		normalised, sortTime, hasTime := normaliseEvent(ev, s.clusterID)
		if !matchesEventFilter(normalised, filter) {
			continue
		}
		sortable = append(sortable, sortableEvent{
			event:    normalised,
			sortTime: sortTime,
			hasTime:  hasTime,
		})
	}

	slices.SortFunc(sortable, func(a, b sortableEvent) int {
		if a.hasTime != b.hasTime {
			if a.hasTime {
				return -1
			}
			return 1
		}
		if a.hasTime && !a.sortTime.Equal(b.sortTime) {
			if a.sortTime.After(b.sortTime) {
				return -1
			}
			return 1
		}
		if cmp := strings.Compare(a.event.Namespace, b.event.Namespace); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.event.Name, b.event.Name)
	})

	items := make([]models.Event, len(sortable))
	for i, item := range sortable {
		items[i] = item.event
	}

	return models.Paginate(items, query, s.clusterID), nil
}

func matchesEventFilter(ev models.Event, filter models.EventFilter) bool {
	if filter.InvolvedKind != "" && !strings.EqualFold(ev.InvolvedObject.Kind, filter.InvolvedKind) {
		return false
	}
	if filter.InvolvedName != "" && ev.InvolvedObject.Name != filter.InvolvedName {
		return false
	}
	if filter.Type != "" && !strings.EqualFold(ev.Type, filter.Type) {
		return false
	}
	return true
}

func normaliseEvent(ev *corev1.Event, clusterID string) (models.Event, time.Time, bool) {
	firstTime, hasFirst := extractFirstEventTime(ev)
	lastTime, hasLast := extractLastEventTime(ev)

	var firstTS *string
	if hasFirst {
		ts := firstTime.UTC().Format(time.RFC3339)
		firstTS = &ts
	}

	var lastTS *string
	if hasLast {
		ts := lastTime.UTC().Format(time.RFC3339)
		lastTS = &ts
	}

	count := ev.Count
	if count <= 0 && ev.Series != nil && ev.Series.Count > 0 {
		count = ev.Series.Count
	}
	if count <= 0 {
		count = 1
	}

	component := ev.Source.Component
	if component == "" {
		component = ev.ReportingController
	}
	host := ev.Source.Host
	if host == "" {
		host = ev.ReportingInstance
	}

	return models.Event{
		ClusterID:      clusterID,
		Name:           ev.Name,
		Namespace:      ev.Namespace,
		Type:           ev.Type,
		Reason:         ev.Reason,
		Message:        ev.Message,
		Count:          count,
		FirstTimestamp: firstTS,
		LastTimestamp:  lastTS,
		InvolvedObject: models.EventInvolvedObject{
			Kind:       ev.InvolvedObject.Kind,
			Name:       ev.InvolvedObject.Name,
			Namespace:  ev.InvolvedObject.Namespace,
			UID:        string(ev.InvolvedObject.UID),
			APIVersion: ev.InvolvedObject.APIVersion,
			FieldPath:  ev.InvolvedObject.FieldPath,
		},
		Source: models.EventSource{
			Component: component,
			Host:      host,
		},
	}, lastTime, hasLast
}

func extractFirstEventTime(ev *corev1.Event) (time.Time, bool) {
	if !ev.FirstTimestamp.IsZero() {
		return ev.FirstTimestamp.Time, true
	}
	if !ev.EventTime.IsZero() {
		return ev.EventTime.Time, true
	}
	if !ev.CreationTimestamp.IsZero() {
		return ev.CreationTimestamp.Time, true
	}
	return time.Time{}, false
}

func extractLastEventTime(ev *corev1.Event) (time.Time, bool) {
	if !ev.LastTimestamp.IsZero() {
		return ev.LastTimestamp.Time, true
	}
	if ev.Series != nil && !ev.Series.LastObservedTime.IsZero() {
		return ev.Series.LastObservedTime.Time, true
	}
	if !ev.EventTime.IsZero() {
		return ev.EventTime.Time, true
	}
	if !ev.CreationTimestamp.IsZero() {
		return ev.CreationTimestamp.Time, true
	}
	return time.Time{}, false
}
