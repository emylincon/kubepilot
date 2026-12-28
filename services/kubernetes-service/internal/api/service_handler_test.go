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
	servicesPath         = "/api/v1/services"
	serviceEndpointsPath = servicesPath + "/payments/api/endpoints"
)

var servicePaths = []string{servicesPath, serviceEndpointsPath}

// stubServiceService returns fixed results and records the arguments it receives.
type stubServiceService struct {
	listResp  models.ListResponse[models.Service]
	endpoints models.ServiceEndpoints
	err       error
	queries   []models.ListQuery
	refs      []resourceRef
}

func (s *stubServiceService) ListServices(
	_ context.Context, query models.ListQuery,
) (models.ListResponse[models.Service], error) {
	s.queries = append(s.queries, query)
	return s.listResp, s.err
}

func (s *stubServiceService) GetServiceEndpoints(
	_ context.Context, namespace, name string,
) (models.ServiceEndpoints, error) {
	s.refs = append(s.refs, resourceRef{namespace, name})
	return s.endpoints, s.err
}

func serveServices(service *stubServiceService, method, target string) *httptest.ResponseRecorder {
	handler := api.NewServiceHandler(discardLogger(), service)
	router := api.NewRouter(
		discardLogger(), "kind-local", api.NewAtomicReadiness(true), nil, nil, nil, nil, nil, handler, nil, nil,
	)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServicesEndpointReturnsNormalisedServices(t *testing.T) {
	t.Parallel()

	timestamp := "2026-01-02T03:04:05Z"
	rec := serveServices(&stubServiceService{listResp: models.ListResponse[models.Service]{
		Items: []models.Service{{
			ClusterID:   "kind-local",
			Name:        "api",
			Namespace:   "payments",
			Type:        "NodePort",
			ClusterIP:   "10.96.0.10",
			ExternalIPs: []string{"203.0.113.5"},
			Ports: []models.ServicePort{
				{Name: "http", Protocol: "TCP", Port: 80, TargetPort: "8080", NodePort: 30080},
			},
			Selector:  map[string]string{"app": "api"},
			Labels:    map[string]string{"team": "payments"},
			CreatedAt: &timestamp,
		}},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, http.MethodGet, servicesPath+"?limit=1")

	assertJSONBody(t, rec, `{
		"items": [{
			"cluster_id": "kind-local",
			"name": "api",
			"namespace": "payments",
			"type": "NodePort",
			"cluster_ip": "10.96.0.10",
			"external_ips": ["203.0.113.5"],
			"ports": [{
				"name": "http",
				"protocol": "TCP",
				"port": 80,
				"target_port": "8080",
				"node_port": 30080
			}],
			"selector": {"app": "api"},
			"labels": {"team": "payments"},
			"created_at": "2026-01-02T03:04:05Z"
		}],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestServicesEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := serveServices(&stubServiceService{listResp: models.ListResponse[models.Service]{
		Items:     []models.Service{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, http.MethodGet, servicesPath+"?namespace=empty")

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestServicesEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubServiceService{}
	params := url.Values{
		"namespace":      {"payments"},
		"label_selector": {"app=api"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	serveServices(service, http.MethodGet, servicesPath+"?"+params.Encode())

	assertListQuery(t, service.queries, "app=api", 2, 4)
	if got := service.queries[0].Namespace; got != "payments" {
		t.Errorf("expected namespace payments, got %q", got)
	}
}

func TestServicesEndpointAppliesNoFiltersByDefault(t *testing.T) {
	t.Parallel()

	service := &stubServiceService{}
	serveServices(service, http.MethodGet, servicesPath)

	assertListQuery(t, service.queries, "", models.DefaultListLimit, 0)
	if got := service.queries[0].Namespace; got != "" {
		t.Errorf("expected no namespace filter, got %q", got)
	}
}

func TestServicesEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		query    string
		wantCode string
	}{
		{"invalid namespace", "namespace=Not_Valid", "invalid_namespace"},
	}
	tests = append(tests, invalidListQueries...)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubServiceService{}
			rec := serveServices(service, http.MethodGet, servicesPath+"?"+tc.query)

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

func TestServiceEndpointsEndpointReturnsAddresses(t *testing.T) {
	t.Parallel()

	service := &stubServiceService{endpoints: models.ServiceEndpoints{
		ClusterID:         "kind-local",
		ServiceName:       "api",
		Namespace:         "payments",
		ReadyAddresses:    2,
		NotReadyAddresses: 1,
		Subsets: []models.EndpointSubset{{
			Addresses: []models.EndpointAddress{
				{IP: "10.244.0.1", NodeName: "worker"},
				{IP: "10.244.0.2", NodeName: "worker"},
			},
			NotReadyAddresses: []models.EndpointAddress{{IP: "10.244.0.3", NodeName: "worker"}},
			Ports:             []models.EndpointPort{{Name: "http", Port: 8080, Protocol: "TCP"}},
		}},
	}}
	rec := serveServices(service, http.MethodGet, serviceEndpointsPath)

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"service_name": "api",
		"namespace": "payments",
		"ready_addresses": 2,
		"not_ready_addresses": 1,
		"subsets": [{
			"addresses": [
				{"ip": "10.244.0.1", "node_name": "worker"},
				{"ip": "10.244.0.2", "node_name": "worker"}
			],
			"not_ready_addresses": [{"ip": "10.244.0.3", "node_name": "worker"}],
			"ports": [{"name": "http", "port": 8080, "protocol": "TCP"}]
		}]
	}`)
	if want := []resourceRef{{"payments", "api"}}; !reflect.DeepEqual(service.refs, want) {
		t.Errorf("expected endpoints lookups %v, got %v", want, service.refs)
	}
}

func TestServiceEndpointsEndpointReturnsEmptySubsets(t *testing.T) {
	t.Parallel()

	rec := serveServices(&stubServiceService{endpoints: models.ServiceEndpoints{
		ClusterID:   "kind-local",
		ServiceName: "api",
		Namespace:   "payments",
		Subsets:     []models.EndpointSubset{},
	}}, http.MethodGet, serviceEndpointsPath)

	assertJSONBody(t, rec, `{
		"cluster_id": "kind-local",
		"service_name": "api",
		"namespace": "payments",
		"ready_addresses": 0,
		"not_ready_addresses": 0,
		"subsets": []
	}`)
}

func TestServiceEndpointsEndpointRejectsInvalidPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		path     string
		wantCode string
	}{
		{"uppercase namespace", "/Payments/api", "invalid_namespace"},
		{"namespace with dot", "/payments.prod/api", "invalid_namespace"},
		{"namespace too long", "/" + strings.Repeat("a", 64) + "/api", "invalid_namespace"},
		{"uppercase name", "/payments/API", "invalid_service_name"},
		{"name with underscore", "/payments/api_1", "invalid_service_name"},
		{"name with encoded slash", "/payments/api%2F1", "invalid_service_name"},
		{"name too long", "/payments/" + strings.Repeat("a", 254), "invalid_service_name"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubServiceService{}
			rec := serveServices(service, http.MethodGet, servicesPath+tc.path+"/endpoints")

			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
			if len(service.refs) != 0 {
				t.Error("expected an invalid path not to reach the service")
			}
		})
	}
}

func TestServiceEndpointsEndpointReportsMissingEndpoints(t *testing.T) {
	t.Parallel()

	// Wrapping the sentinel checks that the handler matches it with errors.Is.
	err := fmt.Errorf("get endpoints %s: %w", sensitiveText, resources.ErrEndpointsNotFound)
	rec := serveServices(&stubServiceService{err: err}, http.MethodGet, serviceEndpointsPath)

	if rec.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", rec.Code)
	}
	assertSafeError(t, rec, "endpoints_not_found")

	var resp models.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}
	if !strings.Contains(resp.Error.Message, "payments/api") {
		t.Errorf("expected the message to identify payments/api, got %q", resp.Error.Message)
	}
}

func TestServiceEndpointsMapUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, path := range servicePaths {
		for _, tc := range upstreamErrors {
			t.Run(path+" "+tc.name, func(t *testing.T) {
				t.Parallel()

				err := fmt.Errorf("read services: %w", tc.err)
				rec := serveServices(&stubServiceService{err: err}, http.MethodGet, path)

				if rec.Code != tc.wantStatus {
					t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
				}
				assertSafeError(t, rec, tc.wantCode)
			})
		}
	}
}

func TestServiceEndpointsRejectOtherMethods(t *testing.T) {
	t.Parallel()

	for _, path := range servicePaths {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			rec := serveServices(&stubServiceService{}, http.MethodPost, path)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("expected status 405, got %d", rec.Code)
			}
			assertSafeError(t, rec, "method_not_allowed")
		})
	}
}
