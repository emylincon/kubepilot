package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	corev1listers "k8s.io/client-go/listers/core/v1"
	"k8s.io/client-go/tools/cache"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const eventsPath = "/api/v1/events"

// stubEventService returns a fixed result and records the arguments it receives.
type stubEventService struct {
	resp    models.ListResponse[models.Event]
	err     error
	queries []models.ListQuery
	filters []models.EventFilter
}

func (s *stubEventService) ListEvents(
	_ context.Context, query models.ListQuery, filter models.EventFilter,
) (models.ListResponse[models.Event], error) {
	s.queries = append(s.queries, query)
	s.filters = append(s.filters, filter)
	return s.resp, s.err
}

func serveEvents(service api.EventReader, method, target string) *httptest.ResponseRecorder {
	handler := api.NewEventHandler(discardLogger(), service)
	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true), api.Handlers{Event: handler})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestEventsEndpointReturnsNormalisedEvents(t *testing.T) {
	t.Parallel()

	first, last := "2026-01-02T03:04:05Z", "2026-01-02T03:09:05Z"
	rec := serveEvents(&stubEventService{resp: models.ListResponse[models.Event]{
		Items: []models.Event{{
			ClusterID:      "kind-local",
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
		}},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, http.MethodGet, eventsPath+"?limit=1")

	assertJSONBody(t, rec, `{
		"items": [{
			"cluster_id": "kind-local",
			"name": "api.17a",
			"namespace": "payments",
			"type": "Warning",
			"reason": "BackOff",
			"message": "Back-off restarting failed container",
			"count": 7,
			"first_timestamp": "2026-01-02T03:04:05Z",
			"last_timestamp": "2026-01-02T03:09:05Z",
			"involved_object": {
				"kind": "Pod",
				"name": "api",
				"namespace": "payments",
				"uid": "pod-uid",
				"api_version": "v1",
				"field_path": "spec.containers{app}"
			},
			"source": {"component": "kubelet", "host": "worker"}
		}],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestEventsEndpointOmitsMissingOptionalFields(t *testing.T) {
	t.Parallel()

	// Events about cluster-scoped objects have no involved namespace.
	rec := serveEvents(&stubEventService{resp: models.ListResponse[models.Event]{
		Items: []models.Event{{
			ClusterID:      "kind-local",
			Name:           "worker.17a",
			Namespace:      "default",
			Type:           "Normal",
			Count:          1,
			InvolvedObject: models.EventInvolvedObject{Kind: "Node", Name: "worker"},
		}},
		Limit:     50,
		ClusterID: "kind-local",
	}}, http.MethodGet, eventsPath)

	assertJSONBody(t, rec, `{
		"items": [{
			"cluster_id": "kind-local",
			"name": "worker.17a",
			"namespace": "default",
			"type": "Normal",
			"reason": "",
			"message": "",
			"count": 1,
			"involved_object": {"kind": "Node", "name": "worker"},
			"source": {}
		}],
		"limit": 50,
		"cluster_id": "kind-local"
	}`)
}

func TestEventsEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := serveEvents(&stubEventService{resp: models.ListResponse[models.Event]{
		Items:     []models.Event{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, http.MethodGet, eventsPath)

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestEventsEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubEventService{}
	params := url.Values{
		"namespace":      {"payments"},
		"label_selector": {"app=api"},
		"involved_kind":  {"Pod"},
		"involved_name":  {"api"},
		"type":           {"Warning"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	serveEvents(service, http.MethodGet, eventsPath+"?"+params.Encode())

	assertListQuery(t, service.queries, "app=api", 2, 4)
	if got := service.queries[0].Namespace; got != "payments" {
		t.Errorf("expected namespace payments, got %q", got)
	}
	want := []models.EventFilter{{InvolvedKind: "Pod", InvolvedName: "api", Type: "Warning"}}
	if !reflect.DeepEqual(service.filters, want) {
		t.Errorf("expected event filters %#v, got %#v", want, service.filters)
	}
}

func TestEventsEndpointAppliesNoFiltersByDefault(t *testing.T) {
	t.Parallel()

	service := &stubEventService{}
	serveEvents(service, http.MethodGet, eventsPath)

	assertListQuery(t, service.queries, "", models.DefaultListLimit, 0)
	if got := service.queries[0].Namespace; got != "" {
		t.Errorf("expected no namespace filter, got %q", got)
	}
	if want := []models.EventFilter{{}}; !reflect.DeepEqual(service.filters, want) {
		t.Errorf("expected no event filters, got %#v", service.filters)
	}
}

func TestEventsEndpointFiltersIgnoreCaseExceptForName(t *testing.T) {
	t.Parallel()

	// The real service is used because either layer may normalise case; only the result matters.
	indexer := cache.NewIndexer(
		cache.MetaNamespaceKeyFunc,
		cache.Indexers{cache.NamespaceIndex: cache.MetaNamespaceIndexFunc},
	)
	for name, eventType := range map[string]string{"started": "Normal", "back-off": "Warning"} {
		if err := indexer.Add(&corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Namespace: "payments", Name: name},
			Type:           eventType,
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: "api"},
		}); err != nil {
			t.Fatalf("failed to add event %s: %v", name, err)
		}
	}
	service := resources.NewEventService(corev1listers.NewEventLister(indexer), nil, "kind-local")

	tests := []struct {
		query string
		want  []string
	}{
		{"type=Warning", []string{"back-off"}},
		{"type=warning", []string{"back-off"}},
		{"type=WARNING", []string{"back-off"}},
		{"type=normal", []string{"started"}},
		{"involved_kind=pod", []string{"back-off", "started"}},
		{"involved_name=api", []string{"back-off", "started"}},
		{"involved_name=API", []string{}},
	}

	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			t.Parallel()

			rec := serveEvents(service, http.MethodGet, eventsPath+"?"+tc.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body)
			}
			var resp models.ListResponse[models.Event]
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("failed to decode response: %v", err)
			}
			got := make([]string, 0, len(resp.Items))
			for _, event := range resp.Items {
				got = append(got, event.Name)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("expected events %v, got %v", tc.want, got)
			}
		})
	}
}

func TestEventsEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		wantCode string
	}{
		{"malformed query string", "type=%zz", "invalid_query"},
		{"invalid namespace", "namespace=Not_Valid", "invalid_namespace"},
		{"empty kind", "involved_kind=", "invalid_involved_kind"},
		{"whitespace kind", "involved_kind=%20%09", "invalid_involved_kind"},
		{"repeated kind", "involved_kind=Pod&involved_kind=Node", "invalid_involved_kind"},
		{"repeated identical kind", "involved_kind=Pod&involved_kind=Pod", "invalid_involved_kind"},
		{"empty name", "involved_name=", "invalid_involved_name"},
		{"whitespace name", "involved_name=%20%09", "invalid_involved_name"},
		{"repeated name", "involved_name=api&involved_name=web", "invalid_involved_name"},
		{"repeated identical name", "involved_name=api&involved_name=api", "invalid_involved_name"},
		{"empty type", "type=", "invalid_event_type"},
		{"whitespace type", "type=%20%09", "invalid_event_type"},
		{"unknown type", "type=Error", "invalid_event_type"},
		{"partial type", "type=Warn", "invalid_event_type"},
		{"comma-separated types", "type=Normal,Warning", "invalid_event_type"},
		{"repeated type", "type=Normal&type=Warning", "invalid_event_type"},
		{"repeated identical type", "type=Normal&type=Normal", "invalid_event_type"},
	}
	tests = append(tests, invalidListQueries...)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubEventService{}
			rec := serveEvents(service, http.MethodGet, eventsPath+"?"+tc.query)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.queries) != 0 {
				t.Error("expected an invalid query not to reach the service")
			}
		})
	}
}

func TestEventsEndpointDoesNotEchoInvalidType(t *testing.T) {
	t.Parallel()

	rec := serveEvents(&stubEventService{}, http.MethodGet, eventsPath+"?type="+sensitiveText)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), sensitiveText) {
		t.Errorf("expected the rejected value to be omitted, got %s", rec.Body)
	}
}

func TestEventsEndpointReportsUnsyncedCache(t *testing.T) {
	t.Parallel()

	// Wrapping the sentinel checks that the handler matches it with errors.Is.
	err := fmt.Errorf("list events %s: %w", sensitiveText, resources.ErrCacheNotSynced)
	rec := serveEvents(&stubEventService{err: err}, http.MethodGet, eventsPath)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", rec.Code)
	}
	assertSafeError(t, rec, "service_unavailable")
}

func TestEventsEndpointMapsUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range upstreamErrors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := fmt.Errorf("list events: %w", tc.err)
			rec := serveEvents(&stubEventService{err: err}, http.MethodGet, eventsPath)

			if rec.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
		})
	}
}

func TestEventsEndpointRejectsOtherMethods(t *testing.T) {
	t.Parallel()

	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()

			rec := serveEvents(&stubEventService{}, method, eventsPath)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("expected status 405, got %d", rec.Code)
			}
			assertSafeError(t, rec, "method_not_allowed")
		})
	}
}
