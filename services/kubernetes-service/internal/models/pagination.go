package models

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"k8s.io/apimachinery/pkg/labels"
)

const (
	// DefaultListLimit is the default page size when no limit query parameter is provided.
	DefaultListLimit = 50
	// MinListLimit is the minimum allowed page size for collection endpoints.
	MinListLimit = 1
	// MaxListLimit is the hard maximum page size for collection endpoints.
	MaxListLimit = 500

	cursorVersion = 1
)

// ListQuery holds validated filtering and pagination parameters for collection queries.
// An empty Namespace queries across all permitted namespaces.
type ListQuery struct {
	Namespace     string
	LabelSelector labels.Selector
	Limit         int
	Offset        int
}

// ListResponse is the reusable paginated collection envelope returned by list endpoints.
type ListResponse[T any] struct {
	Items      []T    `json:"items"`
	Limit      int    `json:"limit"`
	NextCursor string `json:"next_cursor,omitempty"`
	ClusterID  string `json:"cluster_id"`
}

type cursorPayload struct {
	Version int  `json:"v"`
	Offset  *int `json:"offset"`
}

// EncodeCursor encodes a non-negative pagination offset into an opaque, versioned cursor token.
func EncodeCursor(offset int) (string, error) {
	if offset < 0 {
		return "", fmt.Errorf("encode cursor: offset must be non-negative, got %d", offset)
	}
	raw, err := json.Marshal(cursorPayload{
		Version: cursorVersion,
		Offset:  &offset,
	})
	if err != nil {
		return "", fmt.Errorf("encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// DecodeCursor decodes and validates an opaque pagination cursor token, returning its offset.
func DecodeCursor(raw string) (int, error) {
	if raw == "" {
		return 0, errors.New("decode cursor: empty cursor")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, fmt.Errorf("decode cursor: %w", err)
	}

	var payload cursorPayload
	dec := json.NewDecoder(bytes.NewReader(decoded))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		return 0, fmt.Errorf("decode cursor: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return 0, errors.New("decode cursor: trailing data")
	}
	if payload.Version != cursorVersion {
		return 0, fmt.Errorf("decode cursor: unsupported version %d", payload.Version)
	}
	if payload.Offset == nil {
		return 0, errors.New("decode cursor: missing offset")
	}
	if *payload.Offset < 0 {
		return 0, fmt.Errorf("decode cursor: negative offset %d", *payload.Offset)
	}
	return *payload.Offset, nil
}

// Paginate slices items according to query.Offset and query.Limit and wraps the page in a
// ListResponse. Callers must filter and stably sort items before calling Paginate. Out-of-range
// limits and negative offsets are normalized defensively. Items is always non-nil so empty pages
// serialize as JSON [].
func Paginate[T any](items []T, query ListQuery, clusterID string) ListResponse[T] {
	limit := query.Limit
	if limit < MinListLimit {
		limit = DefaultListLimit
	} else if limit > MaxListLimit {
		limit = MaxListLimit
	}

	offset := query.Offset
	if offset < 0 {
		offset = 0
	}

	total := len(items)
	if offset >= total {
		return ListResponse[T]{
			Items:     []T{},
			Limit:     limit,
			ClusterID: clusterID,
		}
	}

	remaining := total - offset
	pageSize := min(limit, remaining)
	end := offset + pageSize

	page := make([]T, pageSize)
	copy(page, items[offset:end])

	var nextCursor string
	if end < total {
		if encoded, err := EncodeCursor(end); err == nil {
			nextCursor = encoded
		}
	}

	return ListResponse[T]{
		Items:      page,
		Limit:      limit,
		NextCursor: nextCursor,
		ClusterID:  clusterID,
	}
}
