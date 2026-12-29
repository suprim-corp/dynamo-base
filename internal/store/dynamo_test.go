package store_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func newTestStore(t *testing.T) *store.Dynamo {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	table := "dynamo_base_test_" + randomSuffix()
	d, err := store.NewDynamo(context.Background(), store.DynamoConfig{
		Table:    table,
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	t.Cleanup(func() {
		// Table is left in place; unique per run and harmless in DynamoDB Local.
	})
	return d
}

func randomSuffix() string {
	n := time.Now().UnixNano()
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, 10)
	for i := range out {
		out[i] = alphabet[n%int64(len(alphabet))]
		n /= int64(len(alphabet))
	}
	return string(out)
}

func TestCollectionLifecycle(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()

	col := map[string]any{
		"id":         "col000000000001",
		"name":       "posts",
		"type":       "base",
		"created":    "2026-01-01 00:00:00.000Z",
		"updated":    "2026-01-01 00:00:00.000Z",
		"system":     false,
		"fields":     []any{},
		"listRule":   "",
		"authToken":  map[string]any{"secret": "s3cr3t", "duration": json.Number("3600")},
		"extraBool":  true,
		"extraNum":   json.Number("12.5"),
		"extraNull":  nil,
		"extraArray": []any{"a", json.Number("1")},
	}

	if err := d.CreateCollection(ctx, col); err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if err := d.CreateCollection(ctx, col); err != store.ErrConflict {
		t.Fatalf("duplicate CreateCollection error = %v, want ErrConflict", err)
	}

	byID, err := d.GetCollection(ctx, "col000000000001")
	if err != nil {
		t.Fatalf("GetCollection by id: %v", err)
	}
	if byID["name"] != "posts" || byID["extraNull"] != nil || byID["extraBool"] != true {
		t.Fatalf("unexpected collection roundtrip: %#v", byID)
	}
	if n, ok := byID["extraNum"].(json.Number); !ok || n.String() != "12.5" {
		t.Fatalf("expected json.Number 12.5, got %#v", byID["extraNum"])
	}

	byName, err := d.GetCollection(ctx, "posts")
	if err != nil {
		t.Fatalf("GetCollection by name: %v", err)
	}
	if byName["id"] != "col000000000001" {
		t.Fatalf("name lookup returned wrong id: %#v", byName["id"])
	}

	list, err := d.ListCollections(ctx)
	if err != nil {
		t.Fatalf("ListCollections: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListCollections len = %d, want 1", len(list))
	}

	// Rename.
	renamed := map[string]any{}
	for k, v := range col {
		renamed[k] = v
	}
	renamed["name"] = "articles"
	if err := d.PutCollection(ctx, renamed, "posts"); err != nil {
		t.Fatalf("PutCollection rename: %v", err)
	}
	if _, err := d.GetCollection(ctx, "posts"); err != store.ErrNotFound {
		t.Fatalf("old name still resolves: err=%v", err)
	}
	if got, err := d.GetCollection(ctx, "articles"); err != nil || got["id"] != "col000000000001" {
		t.Fatalf("new name lookup failed: %v %#v", err, got)
	}

	// Create a conflicting collection with the same name.
	other := map[string]any{"id": "col000000000002", "name": "articles"}
	if err := d.CreateCollection(ctx, other); err != store.ErrConflict {
		t.Fatalf("name conflict error = %v, want ErrConflict", err)
	}

	// Records are removed together with the collection.
	rec1 := map[string]any{"id": "rec000000000001", "title": "first", "created": "2026-01-01 00:00:00.000Z"}
	rec2 := map[string]any{"id": "rec000000000002", "title": "second", "created": "2026-01-02 00:00:00.000Z"}
	if err := d.CreateRecord(ctx, "col000000000001", rec1, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord 1: %v", err)
	}
	if err := d.CreateRecord(ctx, "col000000000001", rec2, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord 2: %v", err)
	}
	if err := d.CreateRecord(ctx, "col000000000001", rec1, store.RecordIndex{}); err != store.ErrConflict {
		t.Fatalf("duplicate record error = %v, want ErrConflict", err)
	}
	recs, err := d.ListRecords(ctx, "col000000000001")
	if err != nil {
		t.Fatalf("ListRecords: %v", err)
	}
	if len(recs) != 2 || recs[0]["id"] != "rec000000000001" || recs[1]["id"] != "rec000000000002" {
		t.Fatalf("ListRecords order/content = %#v", recs)
	}

	if err := d.DeleteCollection(ctx, "col000000000001", "articles"); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	if _, err := d.GetCollection(ctx, "col000000000001"); err != store.ErrNotFound {
		t.Fatalf("collection still exists after delete: %v", err)
	}
	recs, err = d.ListRecords(ctx, "col000000000001")
	if err != nil {
		t.Fatalf("ListRecords after delete: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("records not deleted with collection: %#v", recs)
	}
}

func TestRecordRoundTrip(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()

	rec := map[string]any{
		"id":        "rec000000000001",
		"created":   "2026-01-01 00:00:00.000Z",
		"title":     "hello",
		"count":     json.Number("7"),
		"ratio":     json.Number("1.5"),
		"published": true,
		"meta":      map[string]any{"tags": []any{"a", "b"}},
		"nothing":   nil,
	}
	if err := d.CreateRecord(ctx, "cid1", rec, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}

	got, err := d.GetRecord(ctx, "cid1", "rec000000000001")
	if err != nil {
		t.Fatalf("GetRecord: %v", err)
	}
	if got["title"] != "hello" || got["published"] != true {
		t.Fatalf("roundtrip mismatch: %#v", got)
	}
	if n, ok := got["count"].(json.Number); !ok || n.String() != "7" {
		t.Fatalf("count roundtrip = %#v", got["count"])
	}
	meta, ok := got["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta roundtrip = %#v", got["meta"])
	}
	tags, ok := meta["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "a" {
		t.Fatalf("nested tags roundtrip = %#v", meta["tags"])
	}
	if _, exists := got["nothing"]; !exists || got["nothing"] != nil {
		t.Fatalf("null attribute roundtrip = %#v", got["nothing"])
	}

	old := map[string]any{}
	for k, v := range got {
		old[k] = v
	}
	got["title"] = "updated"
	if err := d.PutRecord(ctx, "cid1", old, got, store.RecordIndex{}); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	again, err := d.GetRecord(ctx, "cid1", "rec000000000001")
	if err != nil {
		t.Fatalf("GetRecord after update: %v", err)
	}
	if again["title"] != "updated" {
		t.Fatalf("update not persisted: %#v", again)
	}

	if err := d.DeleteRecord(ctx, "cid1", "rec000000000001", got, store.RecordIndex{}); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if _, err := d.GetRecord(ctx, "cid1", "rec000000000001"); err != store.ErrNotFound {
		t.Fatalf("record still exists after delete: %v", err)
	}
}

func TestEnsureTableIdempotent(t *testing.T) {
	d := newTestStore(t)
	if err := d.EnsureTable(context.Background()); err != nil {
		t.Fatalf("EnsureTable on existing table: %v", err)
	}
}
