package models

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"testing"
)

const testClusterID = "kind-local"

// rawCursor encodes an arbitrary payload so tests can build cursors EncodeCursor never returns.
func rawCursor(payload string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

// sequence returns the integers from start up to, but excluding, end.
func sequence(start, end int) []int {
	items := make([]int, 0, end-start)
	for i := start; i < end; i++ {
		items = append(items, i)
	}
	return items
}

// marshalToMap checks the wire format, so it decodes into a map instead of the model.
func marshalToMap(t *testing.T, value any) map[string]any {
	t.Helper()

	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("failed to marshal response: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	return fields
}

func TestListLimitConstants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		got  int
		want int
	}{
		{"minimum", MinListLimit, 1},
		{"default", DefaultListLimit, 50},
		{"maximum", MaxListLimit, 500},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if tc.got != tc.want {
				t.Errorf("expected limit %d, got %d", tc.want, tc.got)
			}
		})
	}
}

func TestCursorRoundTrip(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		offset int
	}{
		{"zero", 0},
		{"one", 1},
		{"default page", 50},
		{"large", 1_000_000},
		{"maximum integer", math.MaxInt},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cursor, err := EncodeCursor(tc.offset)
			if err != nil {
				t.Fatalf("expected offset %d to encode, got error: %v", tc.offset, err)
			}
			got, err := DecodeCursor(cursor)
			if err != nil {
				t.Fatalf("expected cursor %q to decode, got error: %v", cursor, err)
			}
			if got != tc.offset {
				t.Errorf("expected offset %d, got %d", tc.offset, got)
			}
		})
	}
}

func TestEncodeCursorUsesVersionedURLSafePayload(t *testing.T) {
	t.Parallel()

	// An offset of 10 gives a payload length that would need padding in padded base64.
	cursor, err := EncodeCursor(10)
	if err != nil {
		t.Fatalf("expected offset to encode, got error: %v", err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		t.Fatalf("expected unpadded URL-safe base64, got %q: %v", cursor, err)
	}

	var got map[string]any
	if err := json.Unmarshal(payload, &got); err != nil {
		t.Fatalf("expected JSON payload, got %q: %v", payload, err)
	}
	want := map[string]any{"v": float64(1), "offset": float64(10)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected payload %v, got %v", want, got)
	}
}

func TestEncodeCursorRejectsNegativeOffset(t *testing.T) {
	t.Parallel()

	for _, offset := range []int{-1, math.MinInt} {
		if cursor, err := EncodeCursor(offset); err == nil {
			t.Errorf("expected an error for offset %d, got cursor %q", offset, cursor)
		}
	}
}

func TestDecodeCursorAcceptsVersionOnePayload(t *testing.T) {
	t.Parallel()

	got, err := DecodeCursor(rawCursor(`{"v":1,"offset":75}`))
	if err != nil {
		t.Fatalf("expected cursor to decode, got error: %v", err)
	}
	if got != 75 {
		t.Errorf("expected offset 75, got %d", got)
	}
}

func TestDecodeCursorRejectsInvalidCursors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		raw  string
	}{
		{"empty string", ""},
		{"whitespace", " "},
		{"invalid base64", "!!!not-base64!!!"},
		{"padded base64", base64.URLEncoding.EncodeToString([]byte(`{"v":1,"offset":10}`))},
		{"unencoded JSON", `{"v":1,"offset":10}`},
		{"plain text payload", rawCursor("not json")},
		{"truncated JSON", rawCursor(`{"v":1,"offset":`)},
		{"null payload", rawCursor(`null`)},
		{"array payload", rawCursor(`[1,10]`)},
		{"unknown field", rawCursor(`{"v":1,"offset":10,"namespace":"payments"}`)},
		{"trailing object", rawCursor(`{"v":1,"offset":10}{"v":1,"offset":20}`)},
		{"trailing scalar", rawCursor(`{"v":1,"offset":10} 1`)},
		{"trailing garbage", rawCursor(`{"v":1,"offset":10}x`)},
		{"missing version", rawCursor(`{"offset":10}`)},
		{"version zero", rawCursor(`{"v":0,"offset":10}`)},
		{"version two", rawCursor(`{"v":2,"offset":10}`)},
		{"negative version", rawCursor(`{"v":-1,"offset":10}`)},
		{"negative offset", rawCursor(`{"v":1,"offset":-1}`)},
		{"string offset", rawCursor(`{"v":1,"offset":"10"}`)},
		{"fractional offset", rawCursor(`{"v":1,"offset":1.5}`)},
		{"overflowing offset", rawCursor(`{"v":1,"offset":99999999999999999999}`)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if offset, err := DecodeCursor(tc.raw); err == nil {
				t.Errorf("expected an error for cursor %q, got offset %d", tc.raw, offset)
			}
		})
	}
}

func TestPaginateReturnsRequestedPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []int
		query ListQuery
		want  []int
		// wantNextOffset is the offset held by NextCursor. Zero means there is no next page.
		wantNextOffset int
	}{
		{"nil items", nil, ListQuery{Limit: 10}, []int{}, 0},
		{"empty items", []int{}, ListQuery{Limit: 10}, []int{}, 0},
		{"nil items with offset", nil, ListQuery{Limit: 10, Offset: 5}, []int{}, 0},
		{"fewer items than limit", sequence(0, 3), ListQuery{Limit: 10}, sequence(0, 3), 0},
		{"items equal limit", sequence(0, 10), ListQuery{Limit: 10}, sequence(0, 10), 0},
		{"one item beyond limit", sequence(0, 11), ListQuery{Limit: 10}, sequence(0, 10), 10},
		{"first page", sequence(0, 25), ListQuery{Limit: 10}, sequence(0, 10), 10},
		{"middle page", sequence(0, 25), ListQuery{Limit: 10, Offset: 10}, sequence(10, 20), 20},
		{"partial last page", sequence(0, 25), ListQuery{Limit: 10, Offset: 20}, sequence(20, 25), 0},
		{"exact last page", sequence(0, 20), ListQuery{Limit: 10, Offset: 10}, sequence(10, 20), 0},
		{"unaligned offset", sequence(0, 25), ListQuery{Limit: 10, Offset: 3}, sequence(3, 13), 13},
		{"minimum limit", sequence(0, 3), ListQuery{Limit: MinListLimit}, sequence(0, 1), 1},
		{"maximum limit", sequence(0, 501), ListQuery{Limit: MaxListLimit}, sequence(0, 500), 500},
		{"offset at last item", sequence(0, 5), ListQuery{Limit: 10, Offset: 4}, sequence(4, 5), 0},
		{"offset equals length", sequence(0, 5), ListQuery{Limit: 10, Offset: 5}, []int{}, 0},
		{"offset beyond length", sequence(0, 5), ListQuery{Limit: 10, Offset: 100}, []int{}, 0},
		{"maximum integer offset", sequence(0, 5), ListQuery{Limit: 10, Offset: math.MaxInt}, []int{}, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := Paginate(tc.items, tc.query, testClusterID)

			if got.Items == nil {
				t.Error("expected non-nil items")
			}
			if !slices.Equal(got.Items, tc.want) {
				t.Errorf("expected items %v, got %v", tc.want, got.Items)
			}
			if got.Limit != tc.query.Limit {
				t.Errorf("expected limit %d, got %d", tc.query.Limit, got.Limit)
			}
			if got.ClusterID != testClusterID {
				t.Errorf("expected cluster_id %q, got %q", testClusterID, got.ClusterID)
			}

			if tc.wantNextOffset == 0 {
				if got.NextCursor != "" {
					t.Errorf("expected no next cursor, got %q", got.NextCursor)
				}
				return
			}
			nextOffset, err := DecodeCursor(got.NextCursor)
			if err != nil {
				t.Fatalf("expected a valid next cursor, got %q: %v", got.NextCursor, err)
			}
			if nextOffset != tc.wantNextOffset {
				t.Errorf("expected next offset %d, got %d", tc.wantNextOffset, nextOffset)
			}
		})
	}
}

func TestPaginateTraversalVisitsEveryItemOnce(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		total     int
		limit     int
		wantPages int
	}{
		{"no items", 0, 10, 1},
		{"single page", 5, 10, 1},
		{"exact multiple", 30, 10, 3},
		{"partial last page", 25, 10, 3},
		{"one item per page", 4, 1, 4},
		{"maximum limit", 1001, MaxListLimit, 3},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			items := sequence(0, tc.total)
			query := ListQuery{Limit: tc.limit}
			var visited []int
			isComplete := false

			// Bounding the loop makes a cursor that never advances fail instead of hang.
			for page := 1; page <= tc.wantPages; page++ {
				resp := Paginate(items, query, testClusterID)
				visited = append(visited, resp.Items...)
				if resp.NextCursor == "" {
					if page != tc.wantPages {
						t.Errorf("expected %d pages, got %d", tc.wantPages, page)
					}
					isComplete = true
					break
				}

				offset, err := DecodeCursor(resp.NextCursor)
				if err != nil {
					t.Fatalf("expected a valid next cursor on page %d: %v", page, err)
				}
				query.Offset = offset
			}

			if !isComplete {
				t.Errorf("expected traversal to end after %d pages", tc.wantPages)
			}
			if !slices.Equal(visited, items) {
				t.Errorf("expected every item once in order, got %v", visited)
			}
		})
	}
}

func TestPaginateSerializesEmptyPageAsArray(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []string
		query ListQuery
	}{
		{"nil items", nil, ListQuery{Limit: 10}},
		{"empty items", []string{}, ListQuery{Limit: 10}},
		{"offset equals length", []string{"a"}, ListQuery{Limit: 10, Offset: 1}},
		{"offset beyond length", []string{"a"}, ListQuery{Limit: 10, Offset: 5}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := marshalToMap(t, Paginate(tc.items, tc.query, testClusterID))

			want := map[string]any{
				"items":      []any{},
				"limit":      float64(10),
				"cluster_id": testClusterID,
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("expected response %v, got %v", want, got)
			}
		})
	}
}

func TestPaginateSerializesPopulatedPage(t *testing.T) {
	t.Parallel()

	type resource struct {
		Name string `json:"name"`
	}
	items := []resource{{Name: "payments-api"}, {Name: "payments-worker"}, {Name: "web"}}

	wantCursor, err := EncodeCursor(2)
	if err != nil {
		t.Fatalf("failed to encode cursor: %v", err)
	}
	got := marshalToMap(t, Paginate(items, ListQuery{Limit: 2}, testClusterID))

	want := map[string]any{
		"items": []any{
			map[string]any{"name": "payments-api"},
			map[string]any{"name": "payments-worker"},
		},
		"limit":       float64(2),
		"next_cursor": wantCursor,
		"cluster_id":  testClusterID,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("expected response %v, got %v", want, got)
	}
}

func TestDecodeCursorRejectsMissingOrNullOffset(t *testing.T) {
	t.Parallel()

	for _, payload := range []string{`{"v":1}`, `{"v":1,"offset":null}`} {
		if offset, err := DecodeCursor(rawCursor(payload)); err == nil {
			t.Errorf("expected error for payload %s, got offset %d", payload, offset)
		}
	}
}
