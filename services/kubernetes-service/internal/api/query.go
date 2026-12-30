package api

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/emylincon/kubepilot/services/kubernetes-service/internal/models"
)

const (
	queryParamNamespace     = "namespace"
	queryParamLabelSelector = "label_selector"
	queryParamLimit         = "limit"
	queryParamCursor        = "cursor"

	errCodeInvalidQuery         = "invalid_query"
	errCodeInvalidNamespace     = "invalid_namespace"
	errCodeInvalidLabelSelector = "invalid_label_selector"
	errCodeInvalidLimit         = "invalid_limit"
	errCodeInvalidCursor        = "invalid_cursor"
)

// QueryValidationError represents a client-facing validation failure for a query parameter.
type QueryValidationError struct {
	Code    string
	Message string
}

// Error implements the error interface.
func (e *QueryValidationError) Error() string {
	return e.Message
}

func singleQueryParam(values url.Values, key, errCode string) (string, error) {
	vals := values[key]
	if len(vals) > 1 {
		return "", &QueryValidationError{
			Code:    errCode,
			Message: fmt.Sprintf("Query parameter '%s' must not be specified more than once.", key),
		}
	}
	if len(vals) == 0 {
		return "", nil
	}
	return vals[0], nil
}

// parseOptionalNonBlankParam returns the trimmed value of key, or an empty string if key is absent.
// If key is repeated or blank, it writes a 400 Bad Request ErrorResponse and returns false.
func parseOptionalNonBlankParam(
	w http.ResponseWriter,
	r *http.Request,
	logger *slog.Logger,
	values url.Values,
	key, errCode string,
) (string, bool) {
	vals, present := values[key]
	if !present {
		return "", true
	}
	if len(vals) > 1 {
		writeError(
			w,
			r,
			logger,
			http.StatusBadRequest,
			errCode,
			fmt.Sprintf("Query parameter '%s' must not be specified more than once.", key),
		)
		return "", false
	}
	trimmed := strings.TrimSpace(vals[0])
	if trimmed == "" {
		writeError(
			w,
			r,
			logger,
			http.StatusBadRequest,
			errCode,
			fmt.Sprintf("Query parameter '%s' must not be blank.", key),
		)
		return "", false
	}
	return trimmed, true
}

// ParseListQuery parses and validates the shared collection query parameters (namespace,
// label_selector, limit, and cursor) from an HTTP request.
func ParseListQuery(r *http.Request) (models.ListQuery, error) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return models.ListQuery{}, &QueryValidationError{
			Code:    errCodeInvalidQuery,
			Message: "The query string is malformed.",
		}
	}

	namespace, err := singleQueryParam(values, queryParamNamespace, errCodeInvalidNamespace)
	if err != nil {
		return models.ListQuery{}, err
	}
	if namespace != "" {
		if errs := validation.IsDNS1123Label(namespace); len(errs) > 0 {
			return models.ListQuery{}, &QueryValidationError{
				Code:    errCodeInvalidNamespace,
				Message: "Query parameter 'namespace' must be a valid DNS-1123 label.",
			}
		}
	}

	rawSelector, err := singleQueryParam(values, queryParamLabelSelector, errCodeInvalidLabelSelector)
	if err != nil {
		return models.ListQuery{}, err
	}
	selector := labels.Everything()
	if rawSelector != "" {
		if strings.TrimSpace(rawSelector) == "" {
			return models.ListQuery{}, &QueryValidationError{
				Code:    errCodeInvalidLabelSelector,
				Message: "Query parameter 'label_selector' must not be blank.",
			}
		}
		parsed, err := labels.Parse(rawSelector)
		if err != nil {
			return models.ListQuery{}, &QueryValidationError{
				Code:    errCodeInvalidLabelSelector,
				Message: "Query parameter 'label_selector' is not a valid Kubernetes label selector.",
			}
		}
		selector = parsed
	}

	rawLimit, err := singleQueryParam(values, queryParamLimit, errCodeInvalidLimit)
	if err != nil {
		return models.ListQuery{}, err
	}
	limit := models.DefaultListLimit
	if rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < models.MinListLimit || parsed > models.MaxListLimit {
			return models.ListQuery{}, &QueryValidationError{
				Code: errCodeInvalidLimit,
				Message: fmt.Sprintf(
					"Query parameter 'limit' must be an integer between %d and %d.",
					models.MinListLimit,
					models.MaxListLimit,
				),
			}
		}
		limit = parsed
	}

	rawCursor, err := singleQueryParam(values, queryParamCursor, errCodeInvalidCursor)
	if err != nil {
		return models.ListQuery{}, err
	}
	offset := 0
	if rawCursor != "" {
		parsed, err := models.DecodeCursor(rawCursor)
		if err != nil {
			return models.ListQuery{}, &QueryValidationError{
				Code:    errCodeInvalidCursor,
				Message: "Query parameter 'cursor' is invalid or malformed.",
			}
		}
		offset = parsed
	}

	return models.ListQuery{
		Namespace:     namespace,
		LabelSelector: selector,
		Limit:         limit,
		Offset:        offset,
	}, nil
}

// ParseListQueryOrWriteError parses the shared collection query parameters from r.
// On validation failure, it writes a 400 Bad Request ErrorResponse and returns false.
func ParseListQueryOrWriteError(w http.ResponseWriter, r *http.Request, logger *slog.Logger) (models.ListQuery, bool) {
	query, err := ParseListQuery(r)
	if err != nil {
		var valErr *QueryValidationError
		if errors.As(err, &valErr) {
			writeError(w, r, logger, http.StatusBadRequest, valErr.Code, valErr.Message)
			return models.ListQuery{}, false
		}
		writeError(w, r, logger, http.StatusBadRequest, errCodeInvalidQuery, "One or more query parameters are invalid.")
		return models.ListQuery{}, false
	}
	return query, true
}
