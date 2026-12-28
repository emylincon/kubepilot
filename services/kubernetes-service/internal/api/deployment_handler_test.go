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

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/resources"
)

const (
	deploymentsPath       = "/api/v1/deployments"
	deploymentPath        = deploymentsPath + "/payments/api"
	deploymentHistoryPath = deploymentPath + "/history"

	// deploymentJSON is the wire format of testDeployment.
	deploymentJSON = `{
		"cluster_id": "kind-local",
		"name": "api",
		"namespace": "payments",
		"replicas": 4,
		"ready_replicas": 2,
		"available_replicas": 1,
		"updated_replicas": 3,
		"unavailable_replicas": 5,
		"health": "degraded",
		"strategy": "RollingUpdate",
		"images": ["api:1.0"],
		"conditions": [{
			"type": "Available",
			"status": "False",
			"reason": "MinimumReplicasUnavailable",
			"message": "Deployment does not have minimum availability.",
			"last_transition_time": "2026-01-02T03:04:05Z"
		}],
		"labels": {"app": "api"},
		"created_at": "2026-01-02T03:04:05Z"
	}`
)

var deploymentPaths = []string{deploymentsPath, deploymentPath, deploymentHistoryPath}

type resourceRef struct {
	namespace string
	name      string
}

// stubDeploymentService returns fixed results and records the arguments it receives.
type stubDeploymentService struct {
	listResp    models.ListResponse[models.Deployment]
	deployment  models.Deployment
	history     models.DeploymentHistory
	err         error
	queries     []models.ListQuery
	statuses    []string
	refs        []resourceRef
	historyRefs []resourceRef
}

func (s *stubDeploymentService) ListDeployments(
	_ context.Context, query models.ListQuery, statusFilter string,
) (models.ListResponse[models.Deployment], error) {
	s.queries = append(s.queries, query)
	s.statuses = append(s.statuses, statusFilter)
	return s.listResp, s.err
}

func (s *stubDeploymentService) GetDeployment(_ context.Context, namespace, name string) (models.Deployment, error) {
	s.refs = append(s.refs, resourceRef{namespace, name})
	return s.deployment, s.err
}

func (s *stubDeploymentService) GetDeploymentHistory(
	_ context.Context, namespace, name string,
) (models.DeploymentHistory, error) {
	s.historyRefs = append(s.historyRefs, resourceRef{namespace, name})
	return s.history, s.err
}

func serveDeployments(service *stubDeploymentService, method, target string) *httptest.ResponseRecorder {
	handler := api.NewDeploymentHandler(discardLogger(), service)
	router := api.NewRouter(
		discardLogger(), "kind-local", api.NewAtomicReadiness(true), nil, nil, nil, nil, handler, nil, nil, nil,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func testDeployment() models.Deployment {
	timestamp := "2026-01-02T03:04:05Z"
	return models.Deployment{
		ClusterID:           "kind-local",
		Name:                "api",
		Namespace:           "payments",
		Replicas:            4,
		ReadyReplicas:       2,
		AvailableReplicas:   1,
		UpdatedReplicas:     3,
		UnavailableReplicas: 5,
		Health:              "degraded",
		Strategy:            "RollingUpdate",
		Images:              []string{"api:1.0"},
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
}

func TestDeploymentsEndpointReturnsNormalisedDeployments(t *testing.T) {
	t.Parallel()

	rec := serveDeployments(&stubDeploymentService{listResp: models.ListResponse[models.Deployment]{
		Items:      []models.Deployment{testDeployment()},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, http.MethodGet, deploymentsPath+"?limit=1")

	assertJSONBody(t, rec, `{
		"items": [`+deploymentJSON+`],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestDeploymentsEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := serveDeployments(&stubDeploymentService{listResp: models.ListResponse[models.Deployment]{
		Items:     []models.Deployment{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, http.MethodGet, deploymentsPath+"?namespace=empty")

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestDeploymentsEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubDeploymentService{}
	params := url.Values{
		"namespace":      {"payments"},
		"label_selector": {"app=api"},
		"status":         {"unhealthy"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	serveDeployments(service, http.MethodGet, deploymentsPath+"?"+params.Encode())

	assertListQuery(t, service.queries, "app=api", 2, 4)
	if got := service.queries[0].Namespace; got != "payments" {
		t.Errorf("expected namespace payments, got %q", got)
	}
	if want := []string{"unhealthy"}; !reflect.DeepEqual(service.statuses, want) {
		t.Errorf("expected status filters %v, got %v", want, service.statuses)
	}
}

func TestDeploymentsEndpointAppliesNoFiltersByDefault(t *testing.T) {
	t.Parallel()

	service := &stubDeploymentService{}
	serveDeployments(service, http.MethodGet, deploymentsPath)

	assertListQuery(t, service.queries, "", models.DefaultListLimit, 0)
	if got := service.queries[0].Namespace; got != "" {
		t.Errorf("expected no namespace filter, got %q", got)
	}
	if want := []string{""}; !reflect.DeepEqual(service.statuses, want) {
		t.Errorf("expected no status filter, got %q", service.statuses)
	}
}

func TestDeploymentsEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		wantCode string
	}{
		{"invalid namespace", "namespace=Not_Valid", "invalid_namespace"},
		{"empty status", "status=", "invalid_status"},
		{"repeated status", "status=healthy&status=degraded", "invalid_status"},
	}
	tests = append(tests, invalidListQueries...)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubDeploymentService{}
			rec := serveDeployments(service, http.MethodGet, deploymentsPath+"?"+tc.query)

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

func TestDeploymentEndpointReturnsNormalisedDeployment(t *testing.T) {
	t.Parallel()

	service := &stubDeploymentService{deployment: testDeployment()}
	rec := serveDeployments(service, http.MethodGet, deploymentPath)

	assertJSONBody(t, rec, deploymentJSON)
	if want := []resourceRef{{"payments", "api"}}; !reflect.DeepEqual(service.refs, want) {
		t.Errorf("expected deployment lookups %v, got %v", want, service.refs)
	}
}

func TestDeploymentHistoryEndpointReturnsRevisions(t *testing.T) {
	t.Parallel()

	timestamp := "2026-01-02T03:04:05Z"
	service := &stubDeploymentService{history: models.DeploymentHistory{
		ClusterID:       "kind-local",
		Deployment:      "api",
		Namespace:       "payments",
		CurrentRevision: 2,
		Revisions: []models.DeploymentRevision{
			{
				Revision:          2,
				ReplicaSet:        "api-new",
				Images:            []string{"api:2.0"},
				Replicas:          3,
				ReadyReplicas:     2,
				AvailableReplicas: 1,
				IsCurrent:         true,
				CreatedAt:         &timestamp,
			},
			{Revision: 1, ReplicaSet: "api-old", Images: []string{"api:1.0"}},
		},
	}}
	rec := serveDeployments(service, http.MethodGet, deploymentHistoryPath)

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"deployment": "api",
		"namespace": "payments",
		"current_revision": 2,
		"revisions": [
			{
				"revision": 2,
				"replica_set": "api-new",
				"images": ["api:2.0"],
				"replicas": 3,
				"ready_replicas": 2,
				"available_replicas": 1,
				"is_current": true,
				"created_at": "2026-01-02T03:04:05Z"
			},
			{
				"revision": 1,
				"replica_set": "api-old",
				"images": ["api:1.0"],
				"replicas": 0,
				"ready_replicas": 0,
				"available_replicas": 0,
				"is_current": false,
				"created_at": null
			}
		]
	}`)
	if want := []resourceRef{{"payments", "api"}}; !reflect.DeepEqual(service.historyRefs, want) {
		t.Errorf("expected history lookups %v, got %v", want, service.historyRefs)
	}
}

func TestDeploymentHistoryEndpointReturnsEmptyRevisions(t *testing.T) {
	t.Parallel()

	rec := serveDeployments(&stubDeploymentService{history: models.DeploymentHistory{
		ClusterID:  "kind-local",
		Deployment: "api",
		Namespace:  "payments",
		Revisions:  []models.DeploymentRevision{},
	}}, http.MethodGet, deploymentHistoryPath)

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"deployment": "api",
		"namespace": "payments",
		"current_revision": 0,
		"revisions": []
	}`)
}

func TestDeploymentEndpointsAcceptSubdomainName(t *testing.T) {
	t.Parallel()

	// Deployment names are DNS-1123 subdomains, so they may contain dots and exceed 63 characters.
	name := "api.v1." + strings.Repeat("a", 63)
	service := &stubDeploymentService{}

	for _, suffix := range []string{"", "/history"} {
		rec := serveDeployments(service, http.MethodGet, deploymentsPath+"/payments/"+name+suffix)
		if rec.Code != http.StatusOK {
			t.Errorf("expected status 200 for suffix %q, got %d", suffix, rec.Code)
		}
	}
	want := []resourceRef{{"payments", name}}
	if !reflect.DeepEqual(service.refs, want) || !reflect.DeepEqual(service.historyRefs, want) {
		t.Errorf("expected lookups %v, got details %v and history %v", want, service.refs, service.historyRefs)
	}
}

func TestDeploymentEndpointsRejectInvalidPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		path     string
		wantCode string
	}{
		{"uppercase namespace", "/Payments/api", "invalid_namespace"},
		{"namespace with dot", "/payments.prod/api", "invalid_namespace"},
		{"namespace too long", "/" + strings.Repeat("a", 64) + "/api", "invalid_namespace"},
		{"uppercase name", "/payments/API", "invalid_deployment_name"},
		{"name with underscore", "/payments/api_1", "invalid_deployment_name"},
		{"name with encoded slash", "/payments/api%2F1", "invalid_deployment_name"},
		{"name too long", "/payments/" + strings.Repeat("a", 254), "invalid_deployment_name"},
	}

	for _, suffix := range []string{"", "/history"} {
		for _, tc := range tests {
			t.Run(tc.name+suffix, func(t *testing.T) {
				t.Parallel()

				service := &stubDeploymentService{}
				rec := serveDeployments(service, http.MethodGet, deploymentsPath+tc.path+suffix)

				if rec.Code != http.StatusBadRequest {
					t.Errorf("expected status 400, got %d", rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
				if len(service.refs)+len(service.historyRefs) != 0 {
					t.Error("expected an invalid path not to reach the service")
				}
			})
		}
	}
}

func TestDeploymentEndpointsReportMissingDeployment(t *testing.T) {
	t.Parallel()

	for _, path := range []string{deploymentPath, deploymentHistoryPath} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			// Wrapping the sentinel checks that the handler matches it with errors.Is.
			err := fmt.Errorf("get deployment %s: %w", sensitiveText, resources.ErrDeploymentNotFound)
			rec := serveDeployments(&stubDeploymentService{err: err}, http.MethodGet, path)

			if rec.Code != http.StatusNotFound {
				t.Errorf("expected status 404, got %d", rec.Code)
			}
			assertSafeError(t, rec, "deployment_not_found")

			var resp models.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("failed to decode error response: %v", err)
			}
			if want := "Deployment payments/api was not found."; resp.Error.Message != want {
				t.Errorf("expected message %q, got %q", want, resp.Error.Message)
			}
		})
	}
}

func TestDeploymentEndpointsReportUnsyncedCache(t *testing.T) {
	t.Parallel()

	for _, path := range deploymentPaths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			err := fmt.Errorf("read deployments: %w", resources.ErrCacheNotSynced)
			rec := serveDeployments(&stubDeploymentService{err: err}, http.MethodGet, path)

			if rec.Code != http.StatusServiceUnavailable {
				t.Errorf("expected status 503, got %d", rec.Code)
			}
			assertSafeError(t, rec, "service_unavailable")
		})
	}
}

func TestDeploymentEndpointsMapUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, path := range deploymentPaths {
		for _, tc := range upstreamErrors {
			t.Run(path+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				err := fmt.Errorf("read deployments: %w", tc.err)
				rec := serveDeployments(&stubDeploymentService{err: err}, http.MethodGet, path)

				if rec.Code != tc.wantStatus {
					t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
			})
		}
	}
}

func TestDeploymentEndpointsRejectOtherMethods(t *testing.T) {
	t.Parallel()

	for _, path := range deploymentPaths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := serveDeployments(&stubDeploymentService{}, http.MethodDelete, path)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("expected status 405, got %d", rec.Code)
			}
			assertSafeError(t, rec, "method_not_allowed")
		})
	}
}
