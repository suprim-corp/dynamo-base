package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestPutRecordIfRevRejectsStaleRevision(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	rec := map[string]any{"id": "rev000000000001", "created": "2026-01-01 00:00:00.000Z", "title": "one"}
	if err := d.CreateRecord(ctx, "cid1", rec, store.RecordIndex{}); err != nil {
		t.Fatal(err)
	}
	first, firstRev, err := d.GetRecordWithRev(ctx, "cid1", "rev000000000001")
	if err != nil {
		t.Fatal(err)
	}
	second := map[string]any{"id": "rev000000000001", "created": "2026-01-01 00:00:00.000Z", "title": "two"}
	if err := d.PutRecordIfRev(ctx, "cid1", first, second, store.RecordIndex{}, firstRev); err != nil {
		t.Fatalf("first conditional update: %v", err)
	}
	stale := map[string]any{"id": "rev000000000001", "created": "2026-01-01 00:00:00.000Z", "title": "stale"}
	if err := d.PutRecordIfRev(ctx, "cid1", first, stale, store.RecordIndex{}, firstRev); !errors.Is(err, store.ErrRecordModified) {
		t.Fatalf("stale conditional update err = %v, want ErrRecordModified", err)
	}
	current, err := d.GetRecord(ctx, "cid1", "rev000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if current["title"] != "two" {
		t.Fatalf("stale update overwrote record: %v", current["title"])
	}
}

func TestDeleteRecordIfRevAndConsistentList(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	for _, id := range []string{"del000000000001", "del000000000002"} {
		rec := map[string]any{"id": id, "created": "2026-01-01 00:00:00.000Z"}
		if err := d.CreateRecord(ctx, "cid1", rec, store.RecordIndex{}); err != nil {
			t.Fatal(err)
		}
	}
	recs, err := d.ListRecordsConsistent(ctx, "cid1")
	if err != nil || len(recs) != 2 {
		t.Fatalf("ListRecordsConsistent = %d, %v", len(recs), err)
	}
	rec, rev, err := d.GetRecordWithRev(ctx, "cid1", "del000000000001")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.DeleteRecordIfRev(ctx, "cid1", "del000000000001", rec, store.RecordIndex{}, "wrong-rev"); !errors.Is(err, store.ErrRecordModified) {
		t.Fatalf("stale delete err = %v, want ErrRecordModified", err)
	}
	if _, err := d.GetRecord(ctx, "cid1", "del000000000001"); err != nil {
		t.Fatalf("record should remain after stale delete: %v", err)
	}
	if err := d.DeleteRecordIfRev(ctx, "cid1", "del000000000001", rec, store.RecordIndex{}, rev); err != nil {
		t.Fatalf("fresh delete: %v", err)
	}
	if _, err := d.GetRecord(ctx, "cid1", "del000000000001"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted record err = %v, want ErrNotFound", err)
	}
}
