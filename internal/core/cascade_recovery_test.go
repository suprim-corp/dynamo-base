package core_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestTruncateCascadeRetryAfterPartialFailure(t *testing.T) {
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_cascade_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &deleteSecondStore{Store: d}
	app := core.New(wrapped)
	authors, err := app.CreateCollection(ctx, map[string]any{
		"name": "authors", "type": "base",
		"fields":   []any{map[string]any{"name": "name", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateCollection(ctx, map[string]any{
		"name": "books", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "author", "type": "relation", "collectionId": authors["id"], "maxSelect": 1, "cascadeDelete": true},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		author, err := app.CreateRecord(ctx, authors, map[string]any{"name": fmt.Sprintf("Author%d", i)}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.CreateRecord(ctx, mustCollection(t, app, "books"), map[string]any{
			"title": fmt.Sprintf("Book%d", i), "author": author["id"],
		}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := app.TruncateCollection(ctx, "authors"); err == nil {
		t.Fatal("expected partial truncate failure")
	}
	books, _ := app.GetCollection(ctx, "books")
	remainingBooks, err := d.ListRecordsConsistent(ctx, books["id"].(string))
	if err != nil || len(remainingBooks) != 1 {
		t.Fatalf("books after partial truncate = %d, %v; want 1", len(remainingBooks), err)
	}
	if err := app.TruncateCollection(ctx, "authors"); err != nil {
		t.Fatalf("retry truncate: %v", err)
	}
	remainingBooks, err = d.ListRecordsConsistent(ctx, books["id"].(string))
	if err != nil || len(remainingBooks) != 0 {
		t.Fatalf("books after retry = %d, %v; want 0", len(remainingBooks), err)
	}
	remainingAuthors, err := d.ListRecordsConsistent(ctx, authors["id"].(string))
	if err != nil || len(remainingAuthors) != 0 {
		t.Fatalf("authors after retry = %d, %v; want 0", len(remainingAuthors), err)
	}
}

func mustCollection(t *testing.T, app *core.App, idOrName string) map[string]any {
	t.Helper()
	col, err := app.GetCollection(context.Background(), idOrName)
	if err != nil {
		t.Fatal(err)
	}
	return col
}
