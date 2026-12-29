package api_test

import (
	"net/http"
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
