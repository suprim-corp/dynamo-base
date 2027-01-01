package api_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
)

func TestBackRelationsAndMultiHopAPI(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	create := func(name string, fields []any) map[string]any {
		status, out := e.do("POST", "/api/collections", su, map[string]any{"name": name, "type": "base", "fields": fields, "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": ""})
		if status != http.StatusOK {
			t.Fatalf("create %s = %d %v", name, status, out)
		}
		return out
	}
	org := create("orgs", []any{map[string]any{"name": "name", "type": "text"}})
	orgID := org["id"].(string)
	status, orgRecord := e.do("POST", "/api/collections/orgs/records", su, map[string]any{"name": "Acme"})
	if status != http.StatusOK {
		t.Fatalf("org record = %d %v", status, orgRecord)
	}
	authors := create("authors", []any{map[string]any{"name": "name", "type": "text"}, map[string]any{"name": "org", "type": "relation", "collectionId": orgID, "indexed": true}})
	authorID := authors["id"].(string)
	books := create("books", []any{map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "author", "type": "relation", "collectionId": authorID, "indexed": true}})
	create("comments", []any{map[string]any{"name": "body", "type": "text"}, map[string]any{"name": "book", "type": "relation", "collectionId": books["id"], "indexed": true}})
	status, author := e.do("POST", "/api/collections/authors/records", su, map[string]any{"name": "Ada", "org": orgRecord["id"]})
	if status != http.StatusOK {
		t.Fatalf("author = %d %v", status, author)
	}
	status, book := e.do("POST", "/api/collections/books/records", su, map[string]any{"title": "Algorithms", "author": author["id"]})
	if status != http.StatusOK {
		t.Fatalf("book = %d %v", status, book)
	}
	bookID := book["id"].(string)
	if status, _ := e.do("POST", "/api/collections/comments/records", su, map[string]any{"body": "first", "book": bookID}); status != http.StatusOK {
		t.Fatalf("comment = %d", status)
	}
	status, listed := e.do("GET", "/api/collections/books/records?expand="+url.QueryEscape("comments_via_book"), su, nil)
	if status != http.StatusOK {
		t.Fatalf("back expand = %d %v", status, listed)
	}
	items := listed["items"].([]any)
	if len(items) != 1 || len(items[0].(map[string]any)["expand"].(map[string]any)["comments_via_book"].([]any)) != 1 {
		t.Fatalf("back expand = %v", listed)
	}
	status, filtered := e.do("GET", "/api/collections/books/records?filter="+url.QueryEscape(`comments_via_book.body = "first"`), su, nil)
	if status != http.StatusOK || filtered["totalItems"] != json.Number("1") {
		t.Fatalf("back filter = %d %v", status, filtered)
	}
	status, direct := e.do("GET", "/api/collections/books/records?filter="+url.QueryEscape(`author.name = "Ada"`), su, nil)
	if status != http.StatusOK || direct["totalItems"] != json.Number("1") {
		t.Fatalf("direct filter = %d %v", status, direct)
	}
	status, authorView := e.do("GET", "/api/collections/authors/records?expand="+url.QueryEscape("org"), su, nil)
	if status != http.StatusOK || len(authorView["items"].([]any)) != 1 {
		t.Fatalf("author expand = %d %v", status, authorView)
	}
	status, multi := e.do("GET", "/api/collections/books/records?filter="+url.QueryEscape(`author.org.name = "Acme"`), su, nil)
	if status != http.StatusOK || multi["totalItems"] != json.Number("1") {
		t.Fatalf("multi-hop filter = %d %v", status, multi)
	}
}

func TestMultiRelationIndexSupportsBackRelation(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	status, tagCol := e.do("POST", "/api/collections", su, map[string]any{"name": "tags", "type": "base", "fields": []any{map[string]any{"name": "name", "type": "text"}}, "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": ""})
	if status != http.StatusOK {
		t.Fatalf("tags = %d %v", status, tagCol)
	}
	tagsID := tagCol["id"].(string)
	addTag := func(name string) map[string]any {
		status, out := e.do("POST", "/api/collections/tags/records", su, map[string]any{"name": name})
		if status != http.StatusOK {
			t.Fatalf("tag = %d %v", status, out)
		}
		return out
	}
	one, two := addTag("go"), addTag("aws")
	status, posts := e.do("POST", "/api/collections", su, map[string]any{"name": "posts", "type": "base", "fields": []any{map[string]any{"name": "title", "type": "text"}, map[string]any{"name": "tags", "type": "relation", "collectionId": tagsID, "maxSelect": 3, "indexed": true}}, "listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": ""})
	if status != http.StatusOK {
		t.Fatalf("posts = %d %v", status, posts)
	}
	if status, _ := e.do("POST", "/api/collections/posts/records", su, map[string]any{"title": "one", "tags": []any{one["id"], two["id"]}}); status != http.StatusOK {
		t.Fatalf("post = %d", status)
	}
	status, out := e.do("GET", "/api/collections/tags/records?expand="+url.QueryEscape("posts_via_tags"), su, nil)
	if status != http.StatusOK {
		t.Fatalf("multi back expand = %d %v", status, out)
	}
	items := out["items"].([]any)
	if len(items) != 2 || len(items[0].(map[string]any)["expand"].(map[string]any)["posts_via_tags"].([]any)) != 1 {
		t.Fatalf("multi back expand = %v", out)
	}
}
