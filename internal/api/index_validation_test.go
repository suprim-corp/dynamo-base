package api_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestIndexedFieldValidation(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	badCollections := []struct {
		name   string
		fields []any
	}{
		{
			name:   "multi select",
			fields: []any{map[string]any{"name": "tags", "type": "select", "maxSelect": 2, "indexed": true}},
		},
		{
			name:   "relation",
			fields: []any{map[string]any{"name": "owner", "type": "relation", "indexed": true}},
		},
		{
			name:   "json",
			fields: []any{map[string]any{"name": "meta", "type": "json", "indexed": true}},
		},
		{
			name:   "non-bool flag",
			fields: []any{map[string]any{"name": "title", "type": "text", "indexed": "yes"}},
		},
		{
			name:   "primary key",
			fields: []any{map[string]any{"name": "id", "type": "text", "primaryKey": true, "indexed": true}},
		},
	}
	for i, tc := range badCollections {
		status, out := e.do("POST", "/api/collections", suToken, map[string]any{
			"name":   fmt.Sprintf("bad_%d", i),
			"type":   "base",
			"fields": tc.fields,
		})
		if status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d %v, want 400", tc.name, status, out)
		}
		data, _ := out["data"].(map[string]any)
		if _, ok := data["fields"]; !ok {
			t.Fatalf("%s: expected fields error, got %v", tc.name, out)
		}
	}

	many := make([]any, 0, 21)
	for i := range 21 {
		many = append(many, map[string]any{"name": fmt.Sprintf("n%d", i), "type": "number", "indexed": true})
	}
	if status, out := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "too_many", "type": "base", "fields": many,
	}); status != http.StatusBadRequest {
		t.Fatalf("too many indexed fields = %d %v, want 400", status, out)
	}

	// Indexed string values are capped so index keys stay within DynamoDB limits.
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "indexed_limits", "type": "base",
		"fields":     []any{map[string]any{"name": "title", "type": "text", "indexed": true}},
		"createRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	status, out := e.do("POST", "/api/collections/indexed_limits/records", "", map[string]any{
		"title": strings.Repeat("a", 401),
	})
	if status != http.StatusBadRequest {
		t.Fatalf("oversized indexed string = %d %v, want 400", status, out)
	}
	data, _ := out["data"].(map[string]any)
	if _, ok := data["title"]; !ok {
		t.Fatalf("expected title field error, got %v", out)
	}
	if status, out := e.do("POST", "/api/collections/indexed_limits/records", "", map[string]any{
		"title": strings.Repeat("a", 400),
	}); status != http.StatusOK {
		t.Fatalf("max-length indexed string = %d %v", status, out)
	}
}

func TestIndexedSchemaChangeRebuilds(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()

	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "later_posts", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "views", "type": "number"},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}

	create := func(body map[string]any) string {
		t.Helper()
		time.Sleep(3 * time.Millisecond)
		st, out := e.do("POST", "/api/collections/later_posts/records", "", body)
		if st != http.StatusOK {
			t.Fatalf("create record = %d %v", st, out)
		}
		return out["id"].(string)
	}
	idHigh := create(map[string]any{"title": "high", "views": 20})
	idLow := create(map[string]any{"title": "low", "views": 5})
	idNone := create(map[string]any{"title": "none"})

	// Mark both fields indexed: existing records must be backfilled.
	status, col = e.do("PATCH", "/api/collections/later_posts", suToken, map[string]any{
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "indexed": true},
			map[string]any{"name": "views", "type": "number", "indexed": true},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("patch collection = %d %v", status, col)
	}

	check := func(q url.Values, want ...string) {
		t.Helper()
		st, out := e.do("GET", "/api/collections/later_posts/records?"+q.Encode(), "", nil)
		if st != http.StatusOK {
			t.Fatalf("list %v = %d %v", q, st, out)
		}
		got := listItemIDs(t, out)
		if len(got) != len(want) {
			t.Fatalf("list %v ids = %v, want %v", q, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("list %v ids = %v, want %v", q, got, want)
			}
		}
	}
	check(url.Values{"sort": {"views"}}, idNone, idLow, idHigh)
	check(url.Values{"filter": {`title = "low"`}}, idLow)
	check(url.Values{"filter": {`views >= 10`}, "sort": {"views"}}, idHigh)

	// Removing the indexed flag falls back to scanning but stays correct.
	status, col = e.do("PATCH", "/api/collections/later_posts", suToken, map[string]any{
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "indexed": true},
			map[string]any{"name": "views", "type": "number"},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("patch unindex = %d %v", status, col)
	}
	check(url.Values{"filter": {`views >= 10`}, "sort": {"views"}}, idHigh)
	status, out := e.do("GET", "/api/collections/later_posts/records?sort=views&cursor=", "", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("cursor after unindex = %d %v, want 400", status, out)
	}

	// Marking a field indexed fails cleanly when existing values cannot fit.
	status, col = e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "bad_backfill", "type": "base",
		"fields":     []any{map[string]any{"name": "longtext", "type": "text"}},
		"createRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create bad_backfill = %d %v", status, col)
	}
	if status, out := e.do("POST", "/api/collections/bad_backfill/records", "", map[string]any{
		"longtext": strings.Repeat("b", 450),
	}); status != http.StatusOK {
		t.Fatalf("create long record = %d %v", status, out)
	}
	status, out = e.do("PATCH", "/api/collections/bad_backfill", suToken, map[string]any{
		"fields": []any{map[string]any{"name": "longtext", "type": "text", "indexed": true}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("bad backfill patch = %d %v, want 400", status, out)
	}
	// The collection schema must be unchanged after the rejected patch.
	status, got := e.do("GET", "/api/collections/bad_backfill", suToken, nil)
	if status != http.StatusOK {
		t.Fatalf("get bad_backfill = %d %v", status, got)
	}
	fields, _ := got["fields"].([]any)
	first, _ := fields[0].(map[string]any)
	if indexed, _ := first["indexed"].(bool); indexed {
		t.Fatalf("rejected patch still marked field indexed: %v", first)
	}
}
