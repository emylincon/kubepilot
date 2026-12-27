package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/labels"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/middleware"
	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

// listRequest builds a list request with params encoded into its query string.
func listRequest(params url.Values) *http.Request {
	target := url.URL{Path: "/api/v1/pods", RawQuery: params.Encode()}
	return httptest.NewRequest(http.MethodGet, target.String(), nil)
}

func mustEncodeCursor(t *testing.T, offset int) string {
	t.Helper()

	cursor, err := models.EncodeCursor(offset)
	if err != nil {
		t.Fatalf("failed to encode cursor: %v", err)
	}
	return cursor
}

type invalidQueryCase struct {
	name     string
	param    string
	value    string
	wantCode string
}

// invalidQueryCases is shared so the parser and the error writer reject the same inputs.
func invalidQueryCases() []invalidQueryCase {
	rawCursor := func(payload string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(payload))
	}

	return []invalidQueryCase{
		{"namespace uppercase", "namespace", "Payments", "invalid_namespace"},
		{"namespace underscore", "namespace", "payments_api", "invalid_namespace"},
		{"namespace leading hyphen", "namespace", "-payments", "invalid_namespace"},
		{"namespace trailing hyphen", "namespace", "payments-", "invalid_namespace"},
		{"namespace too long", "namespace", strings.Repeat("a", 64), "invalid_namespace"},
		{"namespace inner space", "namespace", "pay ments", "invalid_namespace"},
		{"namespace only space", "namespace", " ", "invalid_namespace"},
		{"namespace dot", "namespace", "payments.prod", "invalid_namespace"},
		{"namespace path traversal", "namespace", "../kube-system", "invalid_namespace"},

		{"selector missing key", "label_selector", "=prod", "invalid_label_selector"},
		{"selector unclosed set", "label_selector", "env in (prod", "invalid_label_selector"},
		{"selector set without parentheses", "label_selector", "env in prod", "invalid_label_selector"},
		{"selector invalid key", "label_selector", "-env=prod", "invalid_label_selector"},
		{"selector invalid value", "label_selector", "env=-prod", "invalid_label_selector"},
		{"selector value too long", "label_selector", "env=" + strings.Repeat("a", 64), "invalid_label_selector"},
		{"selector only comma", "label_selector", ",", "invalid_label_selector"},

		{"limit zero", "limit", "0", "invalid_limit"},
		{"limit negative", "limit", "-1", "invalid_limit"},
		{"limit above maximum", "limit", "501", "invalid_limit"},
		{"limit text", "limit", "abc", "invalid_limit"},
		{"limit fractional", "limit", "1.5", "invalid_limit"},
		{"limit only space", "limit", " ", "invalid_limit"},
		{"limit surrounding space", "limit", " 10 ", "invalid_limit"},
		{"limit overflow", "limit", "99999999999999999999", "invalid_limit"},

		{"cursor invalid base64", "cursor", "!!!", "invalid_cursor"},
		{"cursor invalid JSON", "cursor", rawCursor("not json"), "invalid_cursor"},
		{"cursor unknown field", "cursor", rawCursor(`{"v":1,"offset":1,"extra":true}`), "invalid_cursor"},
		{"cursor trailing token", "cursor", rawCursor(`{"v":1,"offset":1}{}`), "invalid_cursor"},
		{"cursor unsupported version", "cursor", rawCursor(`{"v":2,"offset":1}`), "invalid_cursor"},
		{"cursor negative offset", "cursor", rawCursor(`{"v":1,"offset":-1}`), "invalid_cursor"},
	}
}

func TestParseListQueryAppliesDefaults(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		params url.Values
	}{
		{"no parameters", nil},
		{"empty parameters", url.Values{
			"namespace": {""}, "label_selector": {""}, "limit": {""}, "cursor": {""},
		}},
		{"unrelated parameter", url.Values{"unrelated": {"value"}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseListQuery(listRequest(tc.params))
			if err != nil {
				t.Fatalf("expected query to parse, got error: %v", err)
			}
			if got.Namespace != "" {
				t.Errorf("expected empty namespace, got %q", got.Namespace)
			}
			if got.Limit != models.DefaultListLimit {
				t.Errorf("expected limit %d, got %d", models.DefaultListLimit, got.Limit)
			}
			if got.Offset != 0 {
				t.Errorf("expected offset 0, got %d", got.Offset)
			}
			if got.LabelSelector == nil {
				t.Fatal("expected a label selector that matches everything, got nil")
			}
			if !got.LabelSelector.Empty() {
				t.Errorf("expected an unrestricted label selector, got %q", got.LabelSelector)
			}
			for _, set := range []labels.Set{nil, {"env": "prod"}} {
				if !got.LabelSelector.Matches(set) {
					t.Errorf("expected default label selector to match %v", set)
				}
			}
		})
	}
}

func TestParseListQueryAcceptsValidNamespace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		namespace string
	}{
		{"simple", "payments"},
		{"hyphenated", "kube-system"},
		{"numeric", "123"},
		{"single character", "a"},
		{"maximum length", strings.Repeat("a", 63)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseListQuery(listRequest(url.Values{"namespace": {tc.namespace}}))
			if err != nil {
				t.Fatalf("expected namespace %q to parse, got error: %v", tc.namespace, err)
			}
			if got.Namespace != tc.namespace {
				t.Errorf("expected namespace %q, got %q", tc.namespace, got.Namespace)
			}
		})
	}
}

func TestParseListQueryLabelSelectorMatchesExpectedLabels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		selector    string
		wantMatch   []labels.Set
		wantNoMatch []labels.Set
	}{
		{
			"equality", "app=payments",
			[]labels.Set{{"app": "payments"}, {"app": "payments", "env": "prod"}},
			[]labels.Set{nil, {"app": "web"}},
		},
		{
			"double equals", "app==payments",
			[]labels.Set{{"app": "payments"}},
			[]labels.Set{{"app": "web"}},
		},
		{
			"inequality", "env!=prod",
			[]labels.Set{nil, {"env": "staging"}},
			[]labels.Set{{"env": "prod"}},
		},
		{
			"set membership", "env in (prod,staging)",
			[]labels.Set{{"env": "prod"}, {"env": "staging"}},
			[]labels.Set{nil, {"env": "dev"}},
		},
		{
			"set exclusion", "env notin (prod,staging)",
			[]labels.Set{nil, {"env": "dev"}},
			[]labels.Set{{"env": "prod"}, {"env": "staging"}},
		},
		{
			"key exists", "env",
			[]labels.Set{{"env": "prod"}},
			[]labels.Set{nil, {"app": "payments"}},
		},
		{
			"key does not exist", "!env",
			[]labels.Set{nil, {"app": "payments"}},
			[]labels.Set{{"env": "prod"}},
		},
		{
			"prefixed key", "app.kubernetes.io/name=payments",
			[]labels.Set{{"app.kubernetes.io/name": "payments"}},
			[]labels.Set{{"name": "payments"}},
		},
		{
			"multiple requirements", "app=payments,env in (prod,staging)",
			[]labels.Set{{"app": "payments", "env": "staging"}},
			[]labels.Set{{"app": "payments"}, {"env": "prod"}, {"app": "payments", "env": "dev"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseListQuery(listRequest(url.Values{"label_selector": {tc.selector}}))
			if err != nil {
				t.Fatalf("expected selector %q to parse, got error: %v", tc.selector, err)
			}
			if got.LabelSelector == nil {
				t.Fatal("expected a label selector, got nil")
			}
			for _, set := range tc.wantMatch {
				if !got.LabelSelector.Matches(set) {
					t.Errorf("expected selector %q to match %v", tc.selector, set)
				}
			}
			for _, set := range tc.wantNoMatch {
				if got.LabelSelector.Matches(set) {
					t.Errorf("expected selector %q not to match %v", tc.selector, set)
				}
			}
		})
	}
}

func TestParseListQueryAcceptsValidLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		limit string
		want  int
	}{
		{"minimum", "1", models.MinListLimit},
		{"typical", "25", 25},
		{"just below maximum", "499", 499},
		{"maximum", "500", models.MaxListLimit},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseListQuery(listRequest(url.Values{"limit": {tc.limit}}))
			if err != nil {
				t.Fatalf("expected limit %q to parse, got error: %v", tc.limit, err)
			}
			if got.Limit != tc.want {
				t.Errorf("expected limit %d, got %d", tc.want, got.Limit)
			}
		})
	}
}

func TestParseListQueryDecodesCursor(t *testing.T) {
	t.Parallel()

	for _, offset := range []int{0, 1, 50, 1_000_000} {
		got, err := ParseListQuery(listRequest(url.Values{"cursor": {mustEncodeCursor(t, offset)}}))
		if err != nil {
			t.Errorf("expected cursor for offset %d to parse, got error: %v", offset, err)
			continue
		}
		if got.Offset != offset {
			t.Errorf("expected offset %d, got %d", offset, got.Offset)
		}
	}
}

func TestParseListQueryCombinesParameters(t *testing.T) {
	t.Parallel()

	got, err := ParseListQuery(listRequest(url.Values{
		"namespace":      {"payments"},
		"label_selector": {"app=payments"},
		"limit":          {"25"},
		"cursor":         {mustEncodeCursor(t, 75)},
	}))
	if err != nil {
		t.Fatalf("expected query to parse, got error: %v", err)
	}
	if got.Namespace != "payments" {
		t.Errorf("expected namespace %q, got %q", "payments", got.Namespace)
	}
	if got.Limit != 25 {
		t.Errorf("expected limit 25, got %d", got.Limit)
	}
	if got.Offset != 75 {
		t.Errorf("expected offset 75, got %d", got.Offset)
	}
	if got.LabelSelector == nil {
		t.Fatal("expected a label selector, got nil")
	}
	if !got.LabelSelector.Matches(labels.Set{"app": "payments"}) {
		t.Error("expected label selector to match app=payments")
	}
	if got.LabelSelector.Matches(labels.Set{"app": "web"}) {
		t.Error("expected label selector not to match app=web")
	}
}

func TestParseListQueryRejectsInvalidParameters(t *testing.T) {
	t.Parallel()

	for _, tc := range invalidQueryCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := ParseListQuery(listRequest(url.Values{tc.param: {tc.value}})); err == nil {
				t.Errorf("expected an error for %s %q", tc.param, tc.value)
			}
		})
	}
}

func TestParseListQueryOrWriteErrorReturnsQueryWithoutWriting(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	req := listRequest(url.Values{"namespace": {"payments"}, "limit": {"25"}})

	got, ok := ParseListQueryOrWriteError(rec, req, slog.New(slog.DiscardHandler))

	if !ok {
		t.Fatal("expected a valid query to be accepted")
	}
	if got.Namespace != "payments" || got.Limit != 25 {
		t.Errorf("expected namespace payments and limit 25, got %q and %d", got.Namespace, got.Limit)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("expected no response body, got %s", rec.Body.String())
	}
	if len(rec.Header()) != 0 {
		t.Errorf("expected no response headers, got %v", rec.Header())
	}
	// The recorder keeps only the first status, so this fails if one was already written.
	rec.WriteHeader(http.StatusAccepted)
	if rec.Code != http.StatusAccepted {
		t.Errorf("expected the caller to still control the status, got %d", rec.Code)
	}
}

func TestParseListQueryOrWriteErrorWritesStableError(t *testing.T) {
	t.Parallel()

	const requestID = "req-12345"

	for _, tc := range invalidQueryCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var got models.ListQuery
			var ok bool
			handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got, ok = ParseListQueryOrWriteError(w, r, slog.New(slog.DiscardHandler))
			}))
			req := listRequest(url.Values{tc.param: {tc.value}})
			req.Header.Set(middleware.RequestIDHeader, requestID)
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if ok {
				t.Error("expected an invalid query to be rejected")
			}
			if got.Namespace != "" || got.LabelSelector != nil || got.Limit != 0 || got.Offset != 0 {
				t.Errorf("expected a zero query, got %+v", got)
			}
			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			if contentType := rec.Header().Get("Content-Type"); contentType != "application/json" {
				t.Errorf("expected Content-Type application/json, got %q", contentType)
			}

			body := rec.Body.String()
			var resp models.ErrorResponse
			if err := json.Unmarshal([]byte(body), &resp); err != nil {
				t.Fatalf("failed to decode error response: %v", err)
			}
			if resp.Error.Code != tc.wantCode {
				t.Errorf("expected error code %q, got %q", tc.wantCode, resp.Error.Code)
			}
			if resp.Error.Message == "" {
				t.Error("expected an error message")
			}
			for _, detail := range []string{"strconv", "illegal base64", "invalid character", "unable to parse requirement"} {
				if strings.Contains(resp.Error.Message, detail) {
					t.Errorf("expected message not to expose parser detail %q, got %q", detail, resp.Error.Message)
				}
			}
			if resp.Error.RequestID != requestID {
				t.Errorf("expected request_id %q, got %q", requestID, resp.Error.RequestID)
			}
		})
	}
}

func TestParseListQueryRejectsMalformedRepeatedAndBlankParameters(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		rawQuery string
		wantCode string
	}{
		{name: "malformed percent escape", rawQuery: "namespace=%zz", wantCode: "invalid_query"},
		{name: "raw semicolon separator", rawQuery: "namespace=pay;limit=5", wantCode: "invalid_query"},
		{name: "repeated namespace", rawQuery: "namespace=a&namespace=b", wantCode: "invalid_namespace"},
		{name: "repeated limit", rawQuery: "limit=10&limit=20", wantCode: "invalid_limit"},
		{name: "repeated label_selector", rawQuery: "label_selector=a=b&label_selector=c=d", wantCode: "invalid_label_selector"},
		{name: "repeated cursor", rawQuery: "cursor=a&cursor=b", wantCode: "invalid_cursor"},
		{name: "blank label_selector", rawQuery: "label_selector=%20%20", wantCode: "invalid_label_selector"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(http.MethodGet, "/api/v1/resources?"+tc.rawQuery, nil)
			if _, err := ParseListQuery(req); err == nil {
				t.Fatalf("expected error for raw query %q, got nil", tc.rawQuery)
			}

			rec := httptest.NewRecorder()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			if _, ok := ParseListQueryOrWriteError(rec, req, logger); ok {
				t.Fatalf("expected ParseListQueryOrWriteError to return false for %q", tc.rawQuery)
			}
			if rec.Code != http.StatusBadRequest {
				t.Errorf("expected status 400, got %d", rec.Code)
			}
			var resp models.ErrorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("failed to decode error response: %v", err)
			}
			if resp.Error.Code != tc.wantCode {
				t.Errorf("expected error code %q, got %q", tc.wantCode, resp.Error.Code)
			}
		})
	}
}
