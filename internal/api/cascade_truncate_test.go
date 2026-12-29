package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestTruncateCascadesRelations(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	status, authors := e.do("POST", "/api/collections", su, map[string]any{
		"name": "authors", "type": "base",
		"fields":   []any{map[string]any{"name": "name", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create authors = %d %v", status, authors)
	}
	authorID, _ := authors["id"].(string)
	status, books := e.do("POST", "/api/collections", su, map[string]any{
		"name": "books", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "author", "type": "relation", "collectionId": authorID, "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create books = %d %v", status, books)
	}
	for i := 0; i < 2; i++ {
		status, a := e.do("POST", "/api/collections/authors/records", su, map[string]any{"name": "Author"})
		if status != http.StatusOK {
			t.Fatalf("create author = %d %v", status, a)
		}
		status, b := e.do("POST", "/api/collections/books/records", su, map[string]any{"title": "Book", "author": a["id"]})
		if status != http.StatusOK {
			t.Fatalf("create book = %d %v", status, b)
		}
	}
	if status, _ := e.do("DELETE", "/api/collections/authors/truncate", su, nil); status != http.StatusNoContent {
		t.Fatalf("truncate authors = %d", status)
	}
	status, list := e.do("GET", "/api/collections/books/records", "", nil)
	if status != http.StatusOK || list["totalItems"] != json.Number("0") {
		t.Fatalf("books after truncate = %d %v", status, list)
	}
}
