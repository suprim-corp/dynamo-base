package api_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestNumericStringIndexedQueriesStayCorrect(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name":     "codes",
		"type":     "base",
		"fields":   []any{map[string]any{"name": "code", "type": "text", "indexed": true}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	create := func(body map[string]any) string {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		st, out := e.do("POST", "/api/collections/codes/records", "", body)
		if st != http.StatusOK {
			t.Fatalf("create record = %d %v", st, out)
		}
		return out["id"].(string)
	}
	id9 := create(map[string]any{"code": "9"})
	id10 := create(map[string]any{"code": "10"})
	idABC := create(map[string]any{"code": "abc"})

	list := func(q url.Values) []string {
		t.Helper()
		st, out := e.do("GET", "/api/collections/codes/records?"+q.Encode(), "", nil)
		if st != http.StatusOK {
			t.Fatalf("list %v = %d %v", q, st, out)
		}
		return listItemIDs(t, out)
	}
	got := list(url.Values{"sort": {"code"}})
	if len(got) != 3 || got[0] != id9 || got[1] != id10 || got[2] != idABC {
		t.Fatalf("sort code = %v, want [%s %s %s]", got, id9, id10, idABC)
	}
	if got := list(url.Values{"filter": {`code >= "9"`}}); len(got) != 3 {
		t.Fatalf("code >= \"9\" = %v, want all 3 records", got)
	}
	if got := list(url.Values{"filter": {`code = "10"`}}); len(got) != 1 || got[0] != id10 {
		t.Fatalf("code = \"10\" = %v, want [%s]", got, id10)
	}
	if got := list(url.Values{"filter": {`code = "abc"`}}); len(got) != 1 || got[0] != idABC {
		t.Fatalf("code = \"abc\" = %v, want [%s]", got, idABC)
	}
	// String sorts are not pushed down, so cursor mode is rejected rather than
	// paginating in a different order than the in-memory sort.
	status, out := e.do("GET", "/api/collections/codes/records?sort=code&cursor=", "", nil)
	if status != http.StatusBadRequest {
		t.Fatalf("cursor on string sort = %d %v, want 400", status, out)
	}
}

func TestIndexedFieldTypeChangeRebuildsOrRejects(t *testing.T) {
	e := newEnv(t)
	suToken := e.loginSuperuser()
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name":     "typechange",
		"type":     "base",
		"fields":   []any{map[string]any{"name": "code", "type": "text", "indexed": true}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	create := func(body map[string]any) string {
		t.Helper()
		time.Sleep(2 * time.Millisecond)
		st, out := e.do("POST", "/api/collections/typechange/records", "", body)
		if st != http.StatusOK {
			t.Fatalf("create record = %d %v", st, out)
		}
		return out["id"].(string)
	}
	id10 := create(map[string]any{"code": "10"})
	id20 := create(map[string]any{"code": "20"})

	status, col = e.do("PATCH", "/api/collections/typechange", suToken, map[string]any{
		"fields": []any{map[string]any{"name": "code", "type": "number", "indexed": true}},
	})
	if status != http.StatusOK {
		t.Fatalf("type change patch = %d %v", status, col)
	}
	for _, key := range []string{"indexGen", "indexSig", "indexBuildGen"} {
		if _, exists := col[key]; exists {
			t.Fatalf("collection response leaks internal key %q: %v", key, col)
		}
	}
	list := func(q url.Values) []string {
		t.Helper()
		st, out := e.do("GET", "/api/collections/typechange/records?"+q.Encode(), "", nil)
		if st != http.StatusOK {
			t.Fatalf("list %v = %d %v", q, st, out)
		}
		return listItemIDs(t, out)
	}
	if got := list(url.Values{"filter": {`code = 10`}}); len(got) != 1 || got[0] != id10 {
		t.Fatalf("code = 10 after type change = %v, want [%s]", got, id10)
	}
	got := list(url.Values{"filter": {`code >= 15`}, "sort": {"code"}})
	if len(got) != 1 || got[0] != id20 {
		t.Fatalf("code >= 15 after type change = %v, want [%s]", got, id20)
	}
	got = list(url.Values{"sort": {"code"}})
	if len(got) != 2 || got[0] != id10 || got[1] != id20 {
		t.Fatalf("sort code after type change = %v, want [%s %s]", got, id10, id20)
	}

	status, col = e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "incompatible",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "code", "type": "text", "indexed": true},
		},
		"createRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create incompatible = %d %v", status, col)
	}
	if status, out := e.do("POST", "/api/collections/incompatible/records", "", map[string]any{
		"code": "abc",
	}); status != http.StatusOK {
		t.Fatalf("create incompatible record = %d %v", status, out)
	}
	status, out := e.do("PATCH", "/api/collections/incompatible", suToken, map[string]any{
		"fields": []any{map[string]any{"name": "code", "type": "number", "indexed": true}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("incompatible type change = %d %v, want 400", status, out)
	}
	status, gotCol := e.do("GET", "/api/collections/incompatible", suToken, nil)
	if status != http.StatusOK {
		t.Fatalf("get incompatible = %d %v", status, gotCol)
	}
	fields, _ := gotCol["fields"].([]any)
	first, _ := fields[0].(map[string]any)
	if first["type"] != "text" {
		t.Fatalf("rejected type change altered schema: %v", first)
	}
}
