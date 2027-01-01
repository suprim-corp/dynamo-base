package core_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

// commitHookStore runs a hook once before the first batch commit, so a test
// can change a record between the batch reading it and committing.
type commitHookStore struct {
	store.Store
	commits atomic.Int32
	before  func()
}

func (s *commitHookStore) CommitRecordWrites(ctx context.Context, writes []store.RecordWrite) error {
	if s.commits.Add(1) == 1 && s.before != nil {
		s.before()
	}
	return s.Store.CommitRecordWrites(ctx, writes)
}

func TestBatchCascadeDeleteIsAtomic(t *testing.T) {
	env := newCascadeTestEnv(t)
	ctx := context.Background()
	authors, _ := env.app.GetCollection(ctx, env.authors)
	books, _ := env.app.GetCollection(ctx, env.books)
	other, err := env.app.CreateRecord(ctx, books, map[string]any{"title": "Other"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	super := &core.Actor{IsSuperuser: true}

	// The second request fails, so the author delete and its cascade must not
	// be stored either.
	_, err = env.app.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchDelete, Collection: env.authors, ID: env.authorID},
		{Action: core.BatchUpdate, Collection: env.books, ID: "missingbook0001", Body: map[string]any{"title": "x"}},
	}, super)
	var reqErr *core.BatchRequestError
	if !errors.As(err, &reqErr) || reqErr.Index != 1 || !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("failing batch err = %v, want request 1 not found", err)
	}
	if _, err := env.dynamo.GetRecord(ctx, env.authors, env.authorID); err != nil {
		t.Fatalf("author after failed batch: %v", err)
	}
	if _, err := env.dynamo.GetRecord(ctx, env.books, env.bookID); err != nil {
		t.Fatalf("cascaded book after failed batch: %v", err)
	}

	results, err := env.app.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchDelete, Collection: collectionName(authors), ID: env.authorID},
		{Action: core.BatchUpdate, Collection: env.books, ID: other["id"].(string), Body: map[string]any{"title": "Renamed"}},
	}, super)
	if err != nil || len(results) != 2 {
		t.Fatalf("batch = %v, %v", results, err)
	}
	if _, err := env.dynamo.GetRecord(ctx, env.books, env.bookID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cascaded book after batch: %v", err)
	}
	renamed, err := env.dynamo.GetRecord(ctx, env.books, other["id"].(string))
	if err != nil || renamed["title"] != "Renamed" {
		t.Fatalf("other book = %v, %v", renamed, err)
	}
}

func TestBatchRetriesAfterConcurrentChange(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_batch_retry")
	hooked := &commitHookStore{Store: d}
	app := core.New(hooked)
	ctx := context.Background()
	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "counters", "type": "base",
		"fields":   []any{map[string]any{"name": "label", "type": "text"}, map[string]any{"name": "note", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	rec, err := app.CreateRecord(ctx, col, map[string]any{"label": "start"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := rec["id"].(string)
	hooked.before = func() {
		if _, err := core.New(d).UpdateRecord(ctx, col, id, map[string]any{"note": "concurrent"}, &core.Actor{IsSuperuser: true}, nil); err != nil {
			t.Errorf("concurrent update: %v", err)
		}
	}

	_, err = app.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchUpdate, Collection: "counters", ID: id, Body: map[string]any{"label": "batch"}},
	}, nil)
	if err != nil {
		t.Fatalf("batch after concurrent change: %v", err)
	}
	if hooked.commits.Load() != 2 {
		t.Fatalf("commits = %d, want a retry", hooked.commits.Load())
	}
	stored, err := d.GetRecord(ctx, collectionIDOf(col), id)
	if err != nil || stored["label"] != "batch" || stored["note"] != "concurrent" {
		t.Fatalf("stored = %v, %v; want both changes kept", stored, err)
	}
}

func TestBatchReturnsConflictWhenRetriesRunOut(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_batch_conflict")
	app := core.New(&alwaysModifiedStore{Store: d})
	ctx := context.Background()
	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "notes", "type": "base",
		"fields":   []any{map[string]any{"name": "text", "type": "text"}},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = app.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchCreate, Collection: collectionName(col), Body: map[string]any{"text": "x"}},
	}, nil)
	var reqErr *core.BatchRequestError
	if !errors.Is(err, core.ErrRecordModified) || errors.As(err, &reqErr) {
		t.Fatalf("err = %v, want a batch-level ErrRecordModified", err)
	}
}

// alwaysModifiedStore fails every batch commit as if another client changed a
// record in between.
type alwaysModifiedStore struct{ store.Store }

func (s *alwaysModifiedStore) CommitRecordWrites(context.Context, []store.RecordWrite) error {
	return &store.RecordWriteError{Write: 0, Err: store.ErrRecordModified}
}

func TestBatchRemovesUploadsWhenCommitFails(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_core_batch_files")
	app := core.New(d)
	blobs := blobstore.NewMemory()
	app.SetBlobStore(blobs)
	ctx := context.Background()
	col, err := app.CreateCollection(ctx, map[string]any{
		"name": "docs", "type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "file", "type": "file", "maxSelect": 1, "maxSize": 1024},
		},
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateRecord(ctx, col, map[string]any{"id": "takenid00000001", "title": "taken"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	upload := []core.FileUpload{{Field: "file", Filename: "a.txt", Data: []byte("hello")}}

	// The create succeeds in the batch view, but the commit fails because
	// the id is already stored; the uploaded object must be removed.
	missing := &missingRecordStore{Store: d, hide: "takenid00000001"}
	hidden := core.New(missing)
	hidden.SetBlobStore(blobs)
	_, err = hidden.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchCreate, Collection: "docs", Body: map[string]any{"title": "new"}, Uploads: upload},
		{Action: core.BatchCreate, Collection: "docs", Body: map[string]any{"id": "takenid00000001", "title": "dup"}},
	}, nil)
	var reqErr *core.BatchRequestError
	if !errors.As(err, &reqErr) || reqErr.Index != 1 {
		t.Fatalf("batch err = %v, want request 1 to fail", err)
	}
	if blobs.Len() != 0 {
		t.Fatalf("uploaded objects after failed batch = %v", blobs.Keys())
	}
	stored, err := d.ListRecordsConsistent(ctx, collectionIDOf(col))
	if err != nil || len(stored) != 1 {
		t.Fatalf("records after failed commit = %v, %v; want only the pre-existing one", stored, err)
	}

	results, err := app.ExecuteBatch(ctx, []core.BatchRequest{
		{Action: core.BatchCreate, Collection: "docs", Body: map[string]any{"title": "ok"}, Uploads: upload},
	}, nil)
	if err != nil || len(results) != 1 || blobs.Len() != 1 {
		t.Fatalf("successful batch = %v, %v, objects %v", results, err, blobs.Keys())
	}
}

// missingRecordStore hides one stored record from reads so a batch plans a
// create that only the commit can reject.
type missingRecordStore struct {
	store.Store
	hide string
}

func (s *missingRecordStore) GetRecordWithRev(ctx context.Context, cid, id string) (map[string]any, string, error) {
	if id == s.hide {
		return nil, "", store.ErrNotFound
	}
	return s.Store.GetRecordWithRev(ctx, cid, id)
}

func collectionName(col map[string]any) string { return col["name"].(string) }
func collectionIDOf(col map[string]any) string { return col["id"].(string) }
