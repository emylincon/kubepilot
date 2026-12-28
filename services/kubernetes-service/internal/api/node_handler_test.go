package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const nodesPath = "/api/v1/nodes"

// stubNodeService returns a fixed result and records the queries it receives.
type stubNodeService struct {
	resp    models.ListResponse[models.Node]
	err     error
	queries []models.ListQuery
}

func (s *stubNodeService) ListNodes(
	_ context.Context, query models.ListQuery,
) (models.ListResponse[models.Node], error) {
	s.queries = append(s.queries, query)
	return s.resp, s.err
}

func getNodes(service *stubNodeService, rawQuery string) *httptest.ResponseRecorder {
	handler := api.NewNodeHandler(discardLogger(), service)
	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true), nil, nil, handler, nil, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, nodesPath+"?"+rawQuery, nil))
	return rec
}

func TestNodesEndpointReturnsNormalisedNodes(t *testing.T) {
	t.Parallel()

	ts := "2026-01-02T03:04:05Z"
	rec := getNodes(&stubNodeService{resp: models.ListResponse[models.Node]{
		Items: []models.Node{{
			ClusterID:      "kind-local",
			Name:           "worker",
			Health:         "degraded",
			Status:         "Ready",
			Schedulable:    false,
			Roles:          []string{"worker"},
			KubeletVersion: "v1.34.0",
			Conditions: []models.NodeCondition{{
				Type:               "Ready",
				Status:             "True",
				Reason:             "KubeletReady",
				Message:            "kubelet is posting ready status",
				LastTransitionTime: &ts,
			}},
			Capacity:    models.NodeResources{CPU: "4", Memory: "8Gi", Pods: "110", EphemeralStorage: "100Gi"},
			Allocatable: models.NodeResources{CPU: "3500m", Memory: "7Gi", Pods: "100", EphemeralStorage: "90Gi"},
			Labels:      map[string]string{"zone": "a"},
			CreatedAt:   &ts,
		}},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, "limit=1")

	assertJSONBody(t, rec, `{
		"items": [{
			"cluster_id": "kind-local",
			"name": "worker",
			"health": "degraded",
			"status": "Ready",
			"schedulable": false,
			"roles": ["worker"],
			"kubelet_version": "v1.34.0",
			"conditions": [{
				"type": "Ready",
				"status": "True",
				"reason": "KubeletReady",
				"message": "kubelet is posting ready status",
				"last_transition_time": "2026-01-02T03:04:05Z"
			}],
			"capacity": {"cpu": "4", "memory": "8Gi", "pods": "110", "ephemeral_storage": "100Gi"},
			"allocatable": {"cpu": "3500m", "memory": "7Gi", "pods": "100", "ephemeral_storage": "90Gi"},
			"labels": {"zone": "a"},
			"created_at": "2026-01-02T03:04:05Z"
		}],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestNodesEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := getNodes(&stubNodeService{resp: models.ListResponse[models.Node]{
		Items:     []models.Node{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, "")

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestNodesEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubNodeService{}
	params := url.Values{
		"label_selector": {"zone=a"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	getNodes(service, params.Encode())

	assertListQuery(t, service.queries, "zone=a", 2, 4)
}

func TestNodesEndpointReportsUnsyncedCache(t *testing.T) {
	t.Parallel()

	// Wrapping the sentinel checks that the handler matches it with errors.Is.
	rec := getNodes(&stubNodeService{err: fmt.Errorf("list nodes: %w", resources.ErrCacheNotSynced)}, "")

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("expected status 503, got %d", rec.Code)
	}
	assertSafeError(t, rec, "service_unavailable")
}

func TestNodesEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	for _, tc := range invalidListQueries {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubNodeService{}
			rec := getNodes(service, tc.query)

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

func TestNodesEndpointMapsUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range upstreamErrors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := getNodes(&stubNodeService{err: fmt.Errorf("list nodes: %w", tc.err)}, "")

			if rec.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
		})
	}
}
