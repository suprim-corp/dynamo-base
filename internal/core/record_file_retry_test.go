package core_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type conflictOnceStore struct {
	store.Store
	conflict atomic.Bool
}

func (s *conflictOnceStore) PutRecordIfRev(ctx context.Context, collectionID string, oldRec, rec map[string]any, index store.RecordIndex, expectedRev string) error {
	if s.conflict.CompareAndSwap(true, false) {
		return store.ErrRecordModified
	}
	return s.Store.PutRecordIfRev(ctx, collectionID, oldRec, rec, index, expectedRev)
}

func TestUpdateRecordFileRetryOnModified(t *testing.T) {
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_retry_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &conflictOnceStore{Store: d}
	app := core.New(wrapped)
	blobs := blobstore.NewMemory()
	app.SetBlobStore(blobs)

	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "docs", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "avatar", "type": "file", "maxSelect": 1, "maxSize": 1024},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := app.CreateRecordWithFiles(ctx, col, map[string]any{"title": "one"}, []core.FileUpload{
		{Field: "avatar", Filename: "one.txt", Data: []byte("one")},
	}, nil, nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	oldAvatar := created["avatar"].(string)
	if blobs.Len() != 1 {
		t.Fatalf("blobs after create = %d", blobs.Len())
	}
	wrapped.conflict.Store(true)
	updated, err := app.UpdateRecordWithFiles(ctx, col, created["id"].(string), map[string]any{"title": "two"}, []core.FileUpload{
		{Field: "avatar", Filename: "two.txt", Data: []byte("two")},
	}, nil, nil)
	if err != nil {
		t.Fatalf("update after conflict retry: %v", err)
	}
	newAvatar, _ := updated["avatar"].(string)
	if newAvatar == "" || newAvatar == oldAvatar || updated["title"] != "two" {
		t.Fatalf("updated record = %v", updated)
	}
	if blobs.Len() != 1 {
		t.Fatalf("blobs after retried update = %d, want 1", blobs.Len())
	}
	if _, err := app.OpenFile(ctx, col, updated, oldAvatar); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("old avatar still available: %v", err)
	}
	obj, err := app.OpenFile(ctx, col, updated, newAvatar)
	if err != nil {
		t.Fatalf("new avatar missing: %v", err)
	}
	_ = obj.Body.Close()
}

type deleteSecondStore struct {
	store.Store
	calls atomic.Int32
}

func (s *deleteSecondStore) DeleteRecordIfRev(ctx context.Context, collectionID, recordID string, oldRec map[string]any, index store.RecordIndex, expectedRev string) error {
	if s.calls.Add(1) == 2 {
		return errors.New("simulated transient delete failure")
	}
	return s.Store.DeleteRecordIfRev(ctx, collectionID, recordID, oldRec, index, expectedRev)
}

func TestTruncateFileCleanupSurvivesPartialFailure(t *testing.T) {
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_core_truncate_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &deleteSecondStore{Store: d}
	app := core.New(wrapped)
	blobs := blobstore.NewMemory()
	app.SetBlobStore(blobs)
	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "docs", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "avatar", "type": "file", "maxSelect": 1, "maxSize": 1024},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one.txt", "two.txt"} {
		if _, err := app.CreateRecordWithFiles(ctx, col, map[string]any{"title": name}, []core.FileUpload{
			{Field: "avatar", Filename: name, Data: []byte(name)},
		}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if blobs.Len() != 2 {
		t.Fatalf("blobs before truncate = %d", blobs.Len())
	}
	if err := app.TruncateCollection(ctx, "docs"); err == nil {
		t.Fatal("expected partial truncate failure")
	}
	if blobs.Len() != 1 {
		t.Fatalf("blobs after partial truncate = %d, want 1", blobs.Len())
	}
	remaining, err := d.ListRecordsConsistent(ctx, col["id"].(string))
	if err != nil || len(remaining) != 1 {
		t.Fatalf("remaining records after partial truncate = %d, %v", len(remaining), err)
	}
	if err := app.TruncateCollection(ctx, "docs"); err != nil {
		t.Fatalf("truncate retry: %v", err)
	}
	if blobs.Len() != 0 {
		t.Fatalf("blobs after truncate retry = %d, want 0", blobs.Len())
	}
	remaining, err = d.ListRecordsConsistent(ctx, col["id"].(string))
	if err != nil || len(remaining) != 0 {
		t.Fatalf("remaining records after retry = %d, %v", len(remaining), err)
	}
}
