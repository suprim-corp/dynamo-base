package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestCollectionsAndRecordsAPI(t *testing.T) {
	e := newEnv(t)

	if status, out := e.do("GET", "/api/health", "", nil); status != http.StatusOK || out["code"] != json.Number("200") {
		t.Fatalf("health = %d %v", status, out)
	}

	// Collection endpoints are superuser-only.
	if status, _ := e.do("GET", "/api/collections", "", nil); status != http.StatusForbidden {
		t.Fatalf("unauthenticated collections list status = %d, want 403", status)
	}

	suToken := e.loginSuperuser()

	// Wrong password fails authentication.
	if status, _ := e.do("POST", "/api/collections/_superusers/auth-with-password", "", map[string]any{
		"identity": "admin@example.com",
		"password": "wrong-password",
	}); status != http.StatusBadRequest {
		t.Fatalf("wrong password status = %d, want 400", status)
	}

	// Create a base collection with public CRUD rules except delete.
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
		"name": "posts",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "required": true},
			map[string]any{"name": "views", "type": "number"},
			map[string]any{"name": "published", "type": "bool"},
			map[string]any{"name": "tags", "type": "select", "maxSelect": 3},
		},
		"listRule":   "",
		"viewRule":   "",
		"createRule": "",
		"updateRule": "",
		"deleteRule": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("create collection = %d %v", status, col)
	}
	colID, _ := col["id"].(string)
	if len(colID) != 15 {
		t.Fatalf("collection id = %q, want 15 chars", colID)
	}
	fields, _ := col["fields"].([]any)
	if len(fields) != 5 {
		t.Fatalf("fields = %d, want 5 (auto id + 4 custom)", len(fields))
	}

	// Lookup by name.
	if status, got := e.do("GET", "/api/collections/posts", suToken, nil); status != http.StatusOK || got["id"] != colID {
		t.Fatalf("get collection by name = %d %v", status, got)
	}

	// Unknown field rejected.
	status, out := e.do("POST", "/api/collections/posts/records", "", map[string]any{"title": "x", "bogus": 1})
	if status != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400; body=%v", status, out)
	}
	data, _ := out["data"].(map[string]any)
	if _, ok := data["bogus"]; !ok {
		t.Fatalf("expected field error for bogus, got %v", out)
	}

	// Required field rejected.
	if status, _ := e.do("POST", "/api/collections/posts/records", "", map[string]any{"views": 1}); status != http.StatusBadRequest {
		t.Fatalf("missing required field status = %d, want 400", status)
	}

	// Create two records.
	status, r1 := e.do("POST", "/api/collections/posts/records", "", map[string]any{
		"title":     "Hello",
		"views":     10,
		"published": true,
		"tags":      []any{"news", "go"},
	})
	if status != http.StatusOK {
		t.Fatalf("create record 1 = %d %v", status, r1)
	}
	id1, _ := r1["id"].(string)
	if len(id1) != 15 || r1["title"] != "Hello" || r1["published"] != true ||
		r1["collectionId"] != colID || r1["collectionName"] != "posts" {
		t.Fatalf("unexpected record 1: %v", r1)
	}
	if r1["views"] != json.Number("10") {
		t.Fatalf("views = %#v, want json.Number 10", r1["views"])
	}

	status, r2 := e.do("POST", "/api/collections/posts/records", "", map[string]any{"title": "World", "views": 20})
	if status != http.StatusOK {
		t.Fatalf("create record 2 = %d %v", status, r2)
	}
	id2, _ := r2["id"].(string)

	// Filter (numeric comparison) and sort.
	status, out = e.do("GET", "/api/collections/posts/records?filter="+url.QueryEscape("views > 15")+"&sort=-views", "", nil)
	if status != http.StatusOK || out["totalItems"] != json.Number("1") {
		t.Fatalf("filtered list = %d %v", status, out)
	}
	items, _ := out["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["title"] != "World" {
		t.Fatalf("filtered items = %v", items)
	}

	// Contains filter is case-insensitive (SQLite LIKE semantics).
	status, out = e.do("GET", "/api/collections/posts/records?filter="+url.QueryEscape(`title ~ "hell"`), "", nil)
	if status != http.StatusOK || out["totalItems"] != json.Number("1") {
		t.Fatalf("contains filter = %d %v", status, out)
	}

	// Pagination with deterministic sort.
	status, page2 := e.do("GET", "/api/collections/posts/records?perPage=1&page=2&sort=views", "", nil)
	if status != http.StatusOK || page2["totalItems"] != json.Number("2") || page2["totalPages"] != json.Number("2") {
		t.Fatalf("page 2 meta = %d %v", status, page2)
	}
	page2Items, _ := page2["items"].([]any)
	if len(page2Items) != 1 || page2Items[0].(map[string]any)["title"] != "World" {
		t.Fatalf("page 2 items = %v", page2Items)
	}

	// skipTotal returns -1 totals.
	status, skipped := e.do("GET", "/api/collections/posts/records?skipTotal=1&perPage=1&sort=views", "", nil)
	if status != http.StatusOK || skipped["totalItems"] != json.Number("-1") || skipped["totalPages"] != json.Number("-1") {
		t.Fatalf("skipTotal = %d %v", status, skipped)
	}

	// View single record.
	if status, got := e.do("GET", "/api/collections/posts/records/"+id1, "", nil); status != http.StatusOK || got["title"] != "Hello" {
		t.Fatalf("view record = %d %v", status, got)
	}

	// Partial update keeps other fields.
	status, upd := e.do("PATCH", "/api/collections/posts/records/"+id1, "", map[string]any{"views": 11})
	if status != http.StatusOK || upd["views"] != json.Number("11") || upd["title"] != "Hello" {
		t.Fatalf("update record = %d %v", status, upd)
	}

	// deleteRule is null -> guests get 403, superusers succeed.
	if status, _ := e.do("DELETE", "/api/collections/posts/records/"+id2, "", nil); status != http.StatusForbidden {
		t.Fatalf("guest delete status = %d, want 403", status)
	}
	if status, _ := e.do("DELETE", "/api/collections/posts/records/"+id2, suToken, nil); status != http.StatusNoContent {
		t.Fatalf("superuser delete status = %d, want 204", status)
	}
	if status, _ := e.do("GET", "/api/collections/posts/records/"+id2, "", nil); status != http.StatusNotFound {
		t.Fatalf("deleted record view status = %d, want 404", status)
	}

	// Deleting a collection removes its records.
	if status, _ := e.do("DELETE", "/api/collections/posts", suToken, nil); status != http.StatusNoContent {
		t.Fatalf("delete collection status = %d, want 204", status)
	}
	if status, _ := e.do("GET", "/api/collections/posts", suToken, nil); status != http.StatusNotFound {
		t.Fatalf("deleted collection view status = %d, want 404", status)
	}
}
