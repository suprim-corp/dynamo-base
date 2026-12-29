package core_test

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type cascadeHookStore struct {
	store.Store
	mu      sync.Mutex
	hooks   map[string]func()
	getHook func(collectionID, recordID string)
}

func (s *cascadeHookStore) GetRecord(ctx context.Context, collectionID, recordID string) (map[string]any, error) {
	rec, err := s.Store.GetRecord(ctx, collectionID, recordID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	hook := s.getHook
	s.mu.Unlock()
	if hook != nil {
		hook(collectionID, recordID)
	}
	return rec, nil
}

func (s *cascadeHookStore) setGetHook(fn func(collectionID, recordID string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getHook = fn
}

func (s *cascadeHookStore) ListRecordsConsistent(ctx context.Context, collectionID string) ([]map[string]any, error) {
	records, err := s.Store.ListRecordsConsistent(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	hook := s.hooks[collectionID]
	delete(s.hooks, collectionID)
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return records, nil
}

func (s *cascadeHookStore) setHook(collectionID string, fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks[collectionID] = fn
}

type cascadeTestEnv struct {
	app      *core.App
	store    *cascadeHookStore
	dynamo   *store.Dynamo
	authors  string
	books    string
	authorID string
	bookID   string
}

func newCascadeTestEnv(t *testing.T) *cascadeTestEnv {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_cascade_conc_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	hooked := &cascadeHookStore{Store: d, hooks: map[string]func(){}}
	app := core.New(hooked)
	authors, err := app.CreateCollection(ctx, map[string]any{
		"name": "authors", "type": "base",
		"fields":   []any{map[string]any{"name": "name", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	books, err := app.CreateCollection(ctx, map[string]any{
		"name": "books", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "author", "type": "relation", "collectionId": authors["id"], "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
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
	return &cascadeTestEnv{
		app: app, store: hooked, dynamo: d,
		authors: authors["id"].(string), books: books["id"].(string),
		authorID: author["id"].(string), bookID: book["id"].(string),
	}
}

func TestCascadeReplanCatchesLateChild(t *testing.T) {
	env := newCascadeTestEnv(t)
	ctx := context.Background()
	env.store.setHook(env.books, func() {
		late := map[string]any{
			"id": "latebook0000001", "created": "2026-01-01 00:00:00.000Z",
			"title": "Late", "author": env.authorID,
		}
		if err := env.dynamo.CreateRecord(ctx, env.books, late, store.RecordIndex{}); err != nil {
			t.Errorf("create late book: %v", err)
		}
	})
	if err := env.app.TruncateCollection(ctx, "authors"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	books, err := env.dynamo.ListRecordsConsistent(ctx, env.books)
	if err != nil || len(books) != 0 {
		t.Fatalf("books after truncate = %d, %v; want 0", len(books), err)
	}
}

func TestCascadeRevalidationSkipsDetachedChild(t *testing.T) {
	env := newCascadeTestEnv(t)
	ctx := context.Background()
	env.store.setHook(env.books, func() {
		old, err := env.dynamo.GetRecord(ctx, env.books, env.bookID)
		if err != nil {
			t.Errorf("get book: %v", err)
			return
		}
		updated := map[string]any{"id": old["id"], "created": old["created"], "title": "Detached"}
		if err := env.dynamo.PutRecord(ctx, env.books, old, updated, store.RecordIndex{}); err != nil {
			t.Errorf("detach book: %v", err)
		}
	})
	if err := env.app.TruncateCollection(ctx, "authors"); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	books, err := env.dynamo.ListRecordsConsistent(ctx, env.books)
	if err != nil || len(books) != 1 || books[0]["title"] != "Detached" {
		t.Fatalf("detached book after truncate = %v, %v; want 1 detached book", books, err)
	}
}
