package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func (e *testEnv) listRecords(q url.Values) (int, map[string]any) {
	e.t.Helper()
	return e.do("GET", "/api/collections/indexed_posts/records?"+q.Encode(), "", nil)
}

func listItemIDs(t *testing.T, out map[string]any) []string {
	t.Helper()
	raw, _ := out["items"].([]any)
	ids := make([]string, 0, len(raw))
	for _, el := range raw {
		m, ok := el.(map[string]any)
		if !ok {
			t.Fatalf("item is not an object: %#v", el)
		}
		id, _ := m["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

func assertItemIDs(t *testing.T, label string, out map[string]any, want ...string) {
	t.Helper()
	got := listItemIDs(t, out)
	if len(got) != len(want) {
		t.Fatalf("%s ids = %v, want %v (out=%v)", label, got, want, out)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s ids = %v, want %v", label, got, want)
		}
	}
}

func TestIndexedRecordsAPI(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "indexed_posts",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "indexed": true},
			map[string]any{"name": "views", "type": "number", "indexed": true},
			map[string]any{"name": "published", "type": "bool", "indexed": true},
			map[string]any{"name": "tag", "type": "select", "maxSelect": 1, "indexed": true},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create indexed collection = %d %v", status, col)
	}

	create := func(body map[string]any) string {
		t.Helper()
		time.Sleep(3 * time.Millisecond)
		st, out := e.do("POST", "/api/collections/indexed_posts/records", "", body)
		if st != http.StatusOK {
			t.Fatalf("create record %v = %d %v", body, st, out)
		}
		return out["id"].(string)
	}
	id1 := create(map[string]any{"title": "alpha", "views": 10, "published": true, "tag": "go"})
	id2 := create(map[string]any{"title": "beta", "views": 20, "published": false, "tag": "go"})
	id3 := create(map[string]any{"title": "gamma", "views": 5, "published": true, "tag": "rust"})
	id4 := create(map[string]any{"title": "delta"})

	cases := []struct {
		name string
		q    url.Values
		want []string
	}{
		{"range sort", url.Values{"filter": {`views >= 10`}, "sort": {"views"}}, []string{id1, id2}},
		{"range default sort", url.Values{"filter": {`views > 10`}}, []string{id2}},
		{"upper bound desc", url.Values{"filter": {`views <= 10`}, "sort": {"-views"}}, []string{id1, id3}},
		{"number eq", url.Values{"filter": {`views = 10`}}, []string{id1}},
		{"numeric string eq", url.Values{"filter": {`views = "10"`}}, []string{id1}},
		{"text eq", url.Values{"filter": {`title = "gamma"`}}, []string{id3}},
		{"bool eq", url.Values{"filter": {`published = true`}, "sort": {"created"}}, []string{id1, id3}},
		{"select eq desc", url.Values{"filter": {`tag = "go"`}, "sort": {"-views"}}, []string{id2, id1}},
		{"sort views asc", url.Values{"sort": {"views"}}, []string{id4, id3, id1, id2}},
		{"sort views desc", url.Values{"sort": {"-views"}}, []string{id2, id1, id3, id4}},
		{"sort title", url.Values{"sort": {"title"}}, []string{id1, id2, id4, id3}},
		{"residual contains", url.Values{"filter": {`views >= 5 && title ~ "amm"`}}, []string{id3}},
	}
	for _, tc := range cases {
		status, out := e.listRecords(tc.q)
		if status != http.StatusOK {
			t.Fatalf("%s: status = %d %v", tc.name, status, out)
		}
		assertItemIDs(t, tc.name, out, tc.want...)
	}

	// Cursor pagination uses an opaque keyset cursor.
	cursorQ := url.Values{"filter": {`views >= 0`}, "sort": {"views"}, "perPage": {"2"}, "cursor": {""}}
	status, page1 := e.listRecords(cursorQ)
	if status != http.StatusOK {
		t.Fatalf("cursor page 1 = %d %v", status, page1)
	}
	assertItemIDs(t, "cursor page 1", page1, id3, id1)
	if page1["totalItems"] != json.Number("-1") || page1["totalPages"] != json.Number("-1") || page1["page"] != json.Number("1") {
		t.Fatalf("cursor page 1 envelope = %v", page1)
	}
	next, _ := page1["nextCursor"].(string)
	if next == "" {
		t.Fatalf("cursor page 1 has no nextCursor: %v", page1)
	}
	cursorQ.Set("cursor", next)
	status, page2 := e.listRecords(cursorQ)
	if status != http.StatusOK {
		t.Fatalf("cursor page 2 = %d %v", status, page2)
	}
	assertItemIDs(t, "cursor page 2", page2, id2)
	if _, has := page2["nextCursor"]; has {
		t.Fatalf("last cursor page should not have nextCursor: %v", page2)
	}

	// Updating an indexed value moves the record in the index.
	if status, out := e.do("PATCH", "/api/collections/indexed_posts/records/"+id1, "", map[string]any{
		"views": 30, "title": "omega",
	}); status != http.StatusOK {
		t.Fatalf("update = %d %v", status, out)
	}
	status, out := e.listRecords(url.Values{"filter": {`views = 10`}})
	if status != http.StatusOK || out["totalItems"] != json.Number("0") {
		t.Fatalf("old value still indexed: %d %v", status, out)
	}
	status, out = e.listRecords(url.Values{"filter": {`title = "omega"`}})
	if status != http.StatusOK {
		t.Fatalf("new value query = %d %v", status, out)
	}
	assertItemIDs(t, "new indexed value", out, id1)
	status, out = e.listRecords(url.Values{"sort": {"-views"}})
	if status != http.StatusOK {
		t.Fatalf("sort after update = %d %v", status, out)
	}
	assertItemIDs(t, "sort after update", out, id1, id2, id3, id4)

	// Deleting removes the record from index queries.
	if status, _ := e.do("DELETE", "/api/collections/indexed_posts/records/"+id2, "", nil); status != http.StatusNoContent {
		t.Fatalf("delete = %d", status)
	}
	status, out = e.listRecords(url.Values{"filter": {`views = 20`}})
	if status != http.StatusOK || out["totalItems"] != json.Number("0") {
		t.Fatalf("deleted record still indexed: %d %v", status, out)
	}

	// Empty-string equality must still match records missing the field.
	status, created := e.do("POST", "/api/collections/indexed_posts/records", "", map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("create empty record = %d %v", status, created)
	}
	idEmpty := created["id"].(string)
	status, created = e.do("POST", "/api/collections/indexed_posts/records", "", map[string]any{"title": ""})
	if status != http.StatusOK {
		t.Fatalf("create blank-title record = %d %v", status, created)
	}
	idBlank := created["id"].(string)
	status, out = e.listRecords(url.Values{"filter": {`title = ""`}})
	if status != http.StatusOK {
		t.Fatalf("empty title query = %d %v", status, out)
	}
	gotIDs := listItemIDs(t, out)
	seen := map[string]bool{}
	for _, id := range gotIDs {
		seen[id] = true
	}
	if !seen[idEmpty] || !seen[idBlank] || len(gotIDs) != 2 {
		t.Fatalf("empty title matches = %v, want %v and %v", gotIDs, idEmpty, idBlank)
	}

	// Truncate clears records and index entries; new writes start clean.
	if status, _ := e.do("DELETE", "/api/collections/indexed_posts/truncate", suToken, nil); status != http.StatusNoContent {
		t.Fatalf("truncate = %d", status)
	}
	status, out = e.listRecords(url.Values{"sort": {"views"}})
	if status != http.StatusOK || out["totalItems"] != json.Number("0") {
		t.Fatalf("list after truncate = %d %v", status, out)
	}
	fresh := create(map[string]any{"title": "fresh", "views": 7})
	status, out = e.listRecords(url.Values{"filter": {`views = 7`}})
	if status != http.StatusOK {
		t.Fatalf("fresh query = %d %v", status, out)
	}
	assertItemIDs(t, "after truncate", out, fresh)

	if count, err := e.app.ReindexCollection(t.Context(), "indexed_posts"); err != nil || count != 1 {
		t.Fatalf("ReindexCollection = %d, %v; want 1", count, err)
	}

	// Invalid cursors and unsupported cursor modes return validation errors.
	status, out = e.listRecords(url.Values{"sort": {"views"}, "cursor": {"!!bad"}})
	if status != http.StatusBadRequest || !strings.Contains(stringify(out), "cursor") {
		t.Fatalf("invalid cursor = %d %v", status, out)
	}

	// Unindexed sort cannot use cursor pagination.
	status, plain := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "plain_posts", "type": "base",
		"fields":   []any{map[string]any{"name": "title", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create plain collection = %d %v", status, plain)
	}
	status, out = e.do("GET", "/api/collections/plain_posts/records?sort=title&cursor=", "", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("cursor on unindexed sort = %d %v, want 400", status, out)
	}
}

func stringify(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
