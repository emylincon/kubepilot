package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/api"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const namespacesPath = "/api/v1/namespaces"

// invalidListQueries are rejected by every collection endpoint.
var invalidListQueries = []struct {
	name     string
	query    string
	wantCode string
}{
	{"limit below minimum", "limit=0", "invalid_limit"},
	{"malformed cursor", "cursor=bad", "invalid_cursor"},
	{"malformed label selector", "label_selector=" + url.QueryEscape("invalid==="), "invalid_label_selector"},
}

// upstreamErrors are mapped the same way by every endpoint that reads Kubernetes resources.
var upstreamErrors = []struct {
	name       string
	err        error
	wantStatus int
	wantCode   string
}{
	{"unauthorized", apierrors.NewUnauthorized(sensitiveText), http.StatusUnauthorized, "kubernetes_unauthorized"},
	{
		"forbidden",
		apierrors.NewForbidden(schema.GroupResource{Resource: "resources"}, "", errors.New(sensitiveText)),
		http.StatusForbidden, "kubernetes_forbidden",
	},
	{"unavailable", apierrors.NewServiceUnavailable(sensitiveText), http.StatusServiceUnavailable, "kubernetes_unavailable"},
	{
		"timeout",
		fmt.Errorf("%s: %w", sensitiveText, context.DeadlineExceeded),
		http.StatusGatewayTimeout, "kubernetes_timeout",
	},
	{"unexpected", errors.New(sensitiveText), http.StatusBadGateway, "kubernetes_error"},
}

// stubNamespaceService returns a fixed result and records the queries it receives.
type stubNamespaceService struct {
	resp    models.ListResponse[models.Namespace]
	err     error
	queries []models.ListQuery
}

func (s *stubNamespaceService) ListNamespaces(
	_ context.Context, query models.ListQuery,
) (models.ListResponse[models.Namespace], error) {
	s.queries = append(s.queries, query)
	return s.resp, s.err
}

func getNamespaces(service *stubNamespaceService, rawQuery string) *httptest.ResponseRecorder {
	handler := api.NewNamespaceHandler(discardLogger(), service)
	router := api.NewRouter(discardLogger(), "kind-local", api.NewAtomicReadiness(true), nil, handler, nil, nil, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, namespacesPath+"?"+rawQuery, nil))
	return rec
}

// assertJSONBody compares the exact wire format, so missing and unexpected fields both fail.
func assertJSONBody(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("expected Content-Type application/json, got %q", got)
	}
	var gotJSON, wantJSON any
	if err := json.Unmarshal(rec.Body.Bytes(), &gotJSON); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if err := json.Unmarshal([]byte(want), &wantJSON); err != nil {
		t.Fatalf("failed to decode expected JSON: %v", err)
	}
	if !reflect.DeepEqual(gotJSON, wantJSON) {
		t.Errorf("expected body %s, got %s", want, rec.Body)
	}
}

// assertListQuery checks that the parsed query parameters reached the service.
func assertListQuery(t *testing.T, queries []models.ListQuery, wantSelector string, wantLimit, wantOffset int) {
	t.Helper()

	if len(queries) != 1 {
		t.Fatalf("expected 1 service call, got %d", len(queries))
	}
	query := queries[0]
	if query.LabelSelector == nil || query.LabelSelector.String() != wantSelector {
		t.Errorf("expected label selector %q, got %v", wantSelector, query.LabelSelector)
	}
	if query.Limit != wantLimit {
		t.Errorf("expected limit %d, got %d", wantLimit, query.Limit)
	}
	if query.Offset != wantOffset {
		t.Errorf("expected offset %d, got %d", wantOffset, query.Offset)
	}
}

func mustEncodeCursor(t *testing.T, offset int) string {
	t.Helper()

	cursor, err := models.EncodeCursor(offset)
	if err != nil {
		t.Fatalf("failed to encode cursor: %v", err)
	}
	return cursor
}

func TestNamespacesEndpointReturnsListEnvelope(t *testing.T) {
	t.Parallel()

	ts := "2026-01-02T03:04:05Z"
	rec := getNamespaces(&stubNamespaceService{resp: models.ListResponse[models.Namespace]{
		Items: []models.Namespace{{
			ClusterID: "kind-local",
			Name:      "payments",
			Status:    "Active",
			Labels:    map[string]string{"team": "payments"},
			CreatedAt: &ts,
		}},
		Limit:      1,
		NextCursor: "next-page",
		ClusterID:  "kind-local",
	}}, "limit=1")

	assertJSONBody(t, rec, `{
		"items": [{
			"cluster_id": "kind-local",
			"name": "payments",
			"status": "Active",
			"labels": {"team": "payments"},
			"created_at": "2026-01-02T03:04:05Z"
		}],
		"limit": 1,
		"next_cursor": "next-page",
		"cluster_id": "kind-local"
	}`)
}

func TestNamespacesEndpointReturnsEmptyItems(t *testing.T) {
	t.Parallel()

	rec := getNamespaces(&stubNamespaceService{resp: models.ListResponse[models.Namespace]{
		Items:     []models.Namespace{},
		Limit:     50,
		ClusterID: "kind-local",
	}}, "")

	assertJSONBody(t, rec, `{"items": [], "limit": 50, "cluster_id": "kind-local"}`)
}

func TestNamespacesEndpointPassesQueryToService(t *testing.T) {
	t.Parallel()

	service := &stubNamespaceService{}
	params := url.Values{
		"label_selector": {"team=payments"},
		"limit":          {"2"},
		"cursor":         {mustEncodeCursor(t, 4)},
	}

	getNamespaces(service, params.Encode())

	assertListQuery(t, service.queries, "team=payments", 2, 4)
}

func TestNamespacesEndpointRejectsInvalidQuery(t *testing.T) {
	t.Parallel()

	for _, tc := range invalidListQueries {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			service := &stubNamespaceService{}
			rec := getNamespaces(service, tc.query)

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

func TestNamespacesEndpointMapsKubernetesErrors(t *testing.T) {
	t.Parallel()

	for _, tc := range upstreamErrors {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := getNamespaces(&stubNamespaceService{err: fmt.Errorf("list namespaces: %w", tc.err)}, "")

			if rec.Code != tc.wantStatus {
				t.Errorf("expected status %d, got %d", tc.wantStatus, rec.Code)
			}
			assertSafeError(t, rec, tc.wantCode)
		})
	}
}
