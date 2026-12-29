package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestIndexedMaxLengthNULStringRoundTrip(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name":     "nul_values",
		"type":     "base",
		"fields":   []any{map[string]any{"name": "code", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}

	value := strings.Repeat("\x00", store.MaxIndexedStringLength)
	status, rec := e.do("POST", "/api/collections/nul_values/records", "", map[string]any{"code": value})
	if status != http.StatusOK {
		t.Fatalf("create record = %d %v", status, rec)
	}
	id, _ := rec["id"].(string)

	status, col = e.do("PATCH", "/api/collections/nul_values", suToken, map[string]any{
		"fields": []any{map[string]any{"name": "code", "type": "text", "indexed": true}},
	})
	if status != http.StatusOK {
		t.Fatalf("index rebuild with NUL value = %d %v", status, col)
	}

	next := strings.Repeat("\x00", store.MaxIndexedStringLength-1) + "x"
	status, rec = e.do("PATCH", "/api/collections/nul_values/records/"+id, "", map[string]any{"code": next})
	if status != http.StatusOK {
		t.Fatalf("update record = %d %v", status, rec)
	}
	if rec["code"] != next {
		t.Fatalf("updated code does not round-trip")
	}

	status, out := e.do("GET", "/api/collections/nul_values/records", "", nil)
	if status != http.StatusOK {
		t.Fatalf("list records = %d %v", status, out)
	}
	if got := listItemIDs(t, out); len(got) != 1 || got[0] != id {
		t.Fatalf("list ids = %v, want [%s]", got, id)
	}

	status, _ = e.do("DELETE", "/api/collections/nul_values/records/"+id, "", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete record = %d, want 204", status)
	}
}

func TestIndexedNonASCIICustomRecordIDs(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	idField := map[string]any{
		"name": "id", "type": "text", "system": true, "primaryKey": true, "required": true,
		"min": 15, "max": 15, "pattern": `^[a-zà-ÿ0-9]+$`,
	}
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "unicode_ids", "type": "base",
		"fields":   []any{idField, map[string]any{"name": "title", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	unicodeID := "é" + strings.Repeat("0", 13)
	asciiID := "a" + strings.Repeat("0", 14)
	for _, item := range []map[string]any{
		{"id": unicodeID, "title": "zeta"},
		{"id": asciiID, "title": "alpha"},
	} {
		status, rec := e.do("POST", "/api/collections/unicode_ids/records", "", item)
		if status != http.StatusOK {
			t.Fatalf("create record %v = %d %v", item["id"], status, rec)
		}
	}

	status, col = e.do("PATCH", "/api/collections/unicode_ids", suToken, map[string]any{
		"fields": []any{
			idField,
			map[string]any{"name": "title", "type": "text", "indexed": true},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("index rebuild with non-ASCII id = %d %v", status, col)
	}

	status, out := e.do("GET", "/api/collections/unicode_ids/records?sort="+url.QueryEscape("-title"), "", nil)
	if status != http.StatusOK {
		t.Fatalf("list sorted = %d %v", status, out)
	}
	if got := listItemIDs(t, out); len(got) != 2 || got[0] != unicodeID || got[1] != asciiID {
		t.Fatalf("sorted ids = %v, want [%s %s]", got, unicodeID, asciiID)
	}
	status, out = e.do("GET", "/api/collections/unicode_ids/records?filter="+url.QueryEscape(`title = "zeta"`), "", nil)
	if status != http.StatusOK {
		t.Fatalf("filter = %d %v", status, out)
	}
	if got := listItemIDs(t, out); len(got) != 1 || got[0] != unicodeID {
		t.Fatalf("filter ids = %v, want [%s]", got, unicodeID)
	}
	status, rec := e.do("PATCH", "/api/collections/unicode_ids/records/"+url.PathEscape(unicodeID), "", map[string]any{"title": "omega"})
	if status != http.StatusOK {
		t.Fatalf("update record = %d %v", status, rec)
	}
	status, _ = e.do("DELETE", "/api/collections/unicode_ids/records/"+url.PathEscape(unicodeID), "", nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete record = %d, want 204", status)
	}
}

func TestLongIndexedFieldNameRejectedBeforePendingBuild(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	longField := strings.Repeat("f", 410)
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "long_index", "type": "base",
		"fields":   []any{map[string]any{"name": longField, "type": "text"}},
		"listRule": "", "createRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	status, rec := e.do("POST", "/api/collections/long_index/records", "", map[string]any{
		longField: strings.Repeat("\x00", store.MaxIndexedStringLength),
	})
	if status != http.StatusOK {
		t.Fatalf("create record = %d %v", status, rec)
	}

	status, out := e.do("PATCH", "/api/collections/long_index", suToken, map[string]any{
		"fields": []any{map[string]any{"name": longField, "type": "text", "indexed": true}},
	})
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		t.Fatalf("oversized indexed field = %d %v, want 400/422", status, out)
	}
	raw, err := e.app.GetCollection(t.Context(), "long_index")
	if err != nil {
		t.Fatalf("GetCollection raw: %v", err)
	}
	if raw["indexBuildGen"] != nil {
		t.Fatalf("rejected index left pending build marker: %v", raw["indexBuildGen"])
	}
	// Retrying with the same schema still rejects rather than succeeding as
	// if an index existed.
	status, out = e.do("PATCH", "/api/collections/long_index", suToken, map[string]any{
		"fields": []any{map[string]any{"name": longField, "type": "text", "indexed": true}},
	})
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		t.Fatalf("retry oversized indexed field = %d %v, want 400/422", status, out)
	}
	if status, out := e.do("GET", "/api/collections/long_index/records", "", nil); status != http.StatusOK || len(listItemIDs(t, out)) != 1 {
		t.Fatalf("record list after rejection = %d %v", status, out)
	}
}
