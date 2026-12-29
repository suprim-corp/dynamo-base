package core_test

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type cascadeChainEnv struct {
	app       *core.App
	store     *cascadeHookStore
	dynamo    *store.Dynamo
	authors   string
	books     string
	chapters  string
	authorID  string
	bookID    string
	chapterID string
}

func newCascadeChainEnv(t *testing.T) *cascadeChainEnv {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_chain_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	hooked := &cascadeHookStore{Store: d, hooks: map[string]func(){}}
	app := core.New(hooked)
	rules := map[string]any{
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	}
	authors, err := app.CreateCollection(ctx, map[string]any{
		"name": "c_authors", "type": "base",
		"fields":   []any{map[string]any{"name": "name", "type": "text"}},
		"listRule": rules["listRule"], "viewRule": rules["viewRule"],
		"createRule": rules["createRule"], "updateRule": rules["updateRule"], "deleteRule": rules["deleteRule"],
	})
	if err != nil {
		t.Fatal(err)
	}
	books, err := app.CreateCollection(ctx, map[string]any{
		"name": "c_books", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "author", "type": "relation", "collectionId": authors["id"], "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": rules["listRule"], "viewRule": rules["viewRule"],
		"createRule": rules["createRule"], "updateRule": rules["updateRule"], "deleteRule": rules["deleteRule"],
	})
	if err != nil {
		t.Fatal(err)
	}
	chapters, err := app.CreateCollection(ctx, map[string]any{
		"name": "c_chapters", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "book", "type": "relation", "collectionId": books["id"], "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": rules["listRule"], "viewRule": rules["viewRule"],
		"createRule": rules["createRule"], "updateRule": rules["updateRule"], "deleteRule": rules["deleteRule"],
	})
	if err != nil {
		t.Fatal(err)
	}
	author, err := app.CreateRecord(ctx, authors, map[string]any{"name": "Author"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	book, err := app.CreateRecord(ctx, books, map[string]any{"title": "Book", "author": author["id"]}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	chapter, err := app.CreateRecord(ctx, chapters, map[string]any{"title": "Chapter", "book": book["id"]}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &cascadeChainEnv{
		app: app, store: hooked, dynamo: d,
		authors: authors["id"].(string), books: books["id"].(string), chapters: chapters["id"].(string),
		authorID: author["id"].(string), bookID: book["id"].(string), chapterID: chapter["id"].(string),
	}
}

func TestCascadeReplanCatchesLateGrandchild(t *testing.T) {
	env := newCascadeChainEnv(t)
	ctx := context.Background()
	env.store.setHook(env.chapters, func() {
		late := map[string]any{
			"id": "latechapter0001", "created": "2026-01-01 00:00:00.000Z",
			"title": "Late Chapter", "book": env.bookID,
		}
		if err := env.dynamo.CreateRecord(ctx, env.chapters, late, store.RecordIndex{}); err != nil {
			t.Errorf("create late chapter: %v", err)
		}
	})
	if err := env.app.TruncateCollection(ctx, "c_authors"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	chapters, err := env.dynamo.ListRecordsConsistent(ctx, env.chapters)
	if err != nil || len(chapters) != 0 {
		t.Fatalf("chapters after truncate = %d, %v; want 0", len(chapters), err)
	}
}

func TestCascadeValidationSparesDescendantsOfDetachedParent(t *testing.T) {
	env := newCascadeChainEnv(t)
	ctx := context.Background()
	env.store.setHook(env.books, func() {
		old, err := env.dynamo.GetRecord(ctx, env.books, env.bookID)
		if err != nil {
			t.Errorf("get book: %v", err)
			return
		}
		detached := map[string]any{"id": old["id"], "created": old["created"], "title": "Detached Book"}
		if err := env.dynamo.PutRecord(ctx, env.books, old, detached, store.RecordIndex{}); err != nil {
			t.Errorf("detach book: %v", err)
		}
	})
	if err := env.app.TruncateCollection(ctx, "c_authors"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	books, err := env.dynamo.ListRecordsConsistent(ctx, env.books)
	if err != nil || len(books) != 1 {
		t.Fatalf("books after truncate = %d, %v; want 1", len(books), err)
	}
	chapters, err := env.dynamo.ListRecordsConsistent(ctx, env.chapters)
	if err != nil || len(chapters) != 1 {
		t.Fatalf("chapters after truncate = %d, %v; want 1", len(chapters), err)
	}
}

func TestCascadeRechecksParentDuringDescendantDelete(t *testing.T) {
	env := newCascadeChainEnv(t)
	ctx := context.Background()
	var fired atomic.Bool
	env.store.setGetHook(func(cid, recordID string) {
		if cid != env.chapters || recordID != env.chapterID || !fired.CompareAndSwap(false, true) {
			return
		}
		old, err := env.dynamo.GetRecord(ctx, env.books, env.bookID)
		if err != nil {
			t.Errorf("get book: %v", err)
			return
		}
		detached := map[string]any{"id": old["id"], "created": old["created"], "title": "Detached"}
		if err := env.dynamo.PutRecord(ctx, env.books, old, detached, store.RecordIndex{}); err != nil {
			t.Errorf("detach book: %v", err)
		}
	})
	if err := env.app.TruncateCollection(ctx, "c_authors"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	books, err := env.dynamo.ListRecordsConsistent(ctx, env.books)
	if err != nil || len(books) != 1 {
		t.Fatalf("books after truncate = %d, %v; want 1", len(books), err)
	}
	chapters, err := env.dynamo.ListRecordsConsistent(ctx, env.chapters)
	if err != nil || len(chapters) != 1 {
		t.Fatalf("chapters after truncate = %d, %v; want 1", len(chapters), err)
	}
}
