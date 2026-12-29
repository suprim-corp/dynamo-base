package core_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type flakyRebuildStore struct {
	store.Store
	failNext atomic.Bool
}

func (s *flakyRebuildStore) RebuildIndexes(ctx context.Context, collectionID, generation string, fields []store.IndexField) (int, error) {
	if s.failNext.CompareAndSwap(true, false) {
		return 0, errors.New("simulated rebuild failure")
	}
	return s.Store.RebuildIndexes(ctx, collectionID, generation, fields)
}

func newCoreTestApp(t *testing.T) (*core.App, *flakyRebuildStore) {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	d, err := store.NewDynamo(context.Background(), store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	wrapped := &flakyRebuildStore{Store: d}
	return core.New(wrapped), wrapped
}

func TestFailedIndexRebuildStaysPendingAndRetryHeals(t *testing.T) {
	app, flaky := newCoreTestApp(t)
	ctx := context.Background()

	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "notes", "type": "base",
		"fields":   []any{map[string]any{"name": "code", "type": "text"}},
		"listRule": "", "createRule": "", "updateRule": "",
	})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if _, err := app.CreateRecord(ctx, col, map[string]any{"code": "a"}, nil, nil); err != nil {
		t.Fatalf("CreateRecord a: %v", err)
	}
	if _, err := app.CreateRecord(ctx, col, map[string]any{"code": "b"}, nil, nil); err != nil {
		t.Fatalf("CreateRecord b: %v", err)
	}

	flaky.failNext.Store(true)
	patch := map[string]any{"fields": []any{map[string]any{"name": "code", "type": "text", "indexed": true}}}
	if _, err := app.UpdateCollection(ctx, "notes", patch); err == nil {
		t.Fatal("UpdateCollection succeeded despite simulated rebuild failure")
	}

	// The new schema is saved but queries fall back to scanning; writes during
	// the pending window must still succeed.
	live, err := app.GetCollection(ctx, "notes")
	if err != nil {
		t.Fatalf("GetCollection: %v", err)
	}
	res, err := app.ListRecords(ctx, live, nil, map[string][]string{"filter": {`code = "a"`}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("list while pending = %v, %v; want one record", res.Items, err)
	}
	rec := res.Items[0]
	if _, err := app.UpdateRecord(ctx, live, rec["id"].(string), map[string]any{"code": "c"}, nil, nil); err != nil {
		t.Fatalf("UpdateRecord while pending: %v", err)
	}

	// Retrying the same PATCH must detect the pending rebuild and complete it.
	if _, err := app.UpdateCollection(ctx, "notes", patch); err != nil {
		t.Fatalf("retry UpdateCollection: %v", err)
	}
	raw, err := flaky.Store.GetCollection(ctx, "notes")
	if err != nil {
		t.Fatalf("GetCollection raw: %v", err)
	}
	if raw["indexBuildGen"] != nil {
		t.Fatalf("pending build marker not cleared after retry: %v", raw["indexBuildGen"])
	}
	if raw["indexSig"] != "code:text" {
		t.Fatalf("indexSig = %v, want code:text", raw["indexSig"])
	}
	live, err = app.GetCollection(ctx, "notes")
	if err != nil {
		t.Fatalf("GetCollection after retry: %v", err)
	}
	res, err = app.ListRecords(ctx, live, nil, map[string][]string{"filter": {`code = "c"`}, "sort": {"code"}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("list after retry = %v, %v; want one record", res.Items, err)
	}
	res, err = app.ListRecords(ctx, live, nil, map[string][]string{"filter": {`code = "a"`}})
	if err != nil || len(res.Items) != 0 {
		t.Fatalf("stale value still matches after retry: %v, %v", res.Items, err)
	}
}

func TestPendingRebuildRetryWithRenameCompletes(t *testing.T) {
	app, flaky := newCoreTestApp(t)
	ctx := context.Background()

	col, err := app.CreateCollection(ctx, map[string]any{
		"name":       "pending_src",
		"type":       "base",
		"fields":     []any{map[string]any{"name": "code", "type": "text"}},
		"listRule":   "",
		"createRule": "",
	})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if _, err := app.CreateRecord(ctx, col, map[string]any{"code": "x"}, nil, nil); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}

	flaky.failNext.Store(true)
	indexedFields := []any{map[string]any{"name": "code", "type": "text", "indexed": true}}
	if _, err := app.UpdateCollection(ctx, "pending_src", map[string]any{"fields": indexedFields}); err == nil {
		t.Fatal("expected simulated rebuild failure")
	}

	renamed, err := app.UpdateCollection(ctx, "pending_src", map[string]any{
		"name":   "pending_dst",
		"fields": indexedFields,
	})
	if err != nil {
		t.Fatalf("retry with rename: %v", err)
	}
	if renamed["name"] != "pending_dst" {
		t.Fatalf("renamed collection name = %v, want pending_dst", renamed["name"])
	}
	raw, err := flaky.Store.GetCollection(ctx, "pending_dst")
	if err != nil {
		t.Fatalf("GetCollection raw: %v", err)
	}
	if raw["indexBuildGen"] != nil {
		t.Fatalf("pending build marker not cleared: %v", raw["indexBuildGen"])
	}
	live, err := app.GetCollection(ctx, "pending_dst")
	if err != nil {
		t.Fatalf("GetCollection: %v", err)
	}
	if _, err := app.GetCollection(ctx, "pending_src"); err == nil {
		t.Fatal("old collection name still resolves after rename")
	}
	res, err := app.ListRecords(ctx, live, nil, map[string][]string{"filter": {`code = "x"`}, "sort": {"code"}})
	if err != nil || len(res.Items) != 1 {
		t.Fatalf("list after rename + rebuild = %v, %v; want one record", res.Items, err)
	}
}
