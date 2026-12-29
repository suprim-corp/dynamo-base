package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestRecordWriteGuardRejectsStaleIndexState(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()

	col := map[string]any{
		"id": "colguard00000001", "name": "guarded", "type": "base",
		"indexGen": "g1", "indexSig": "",
	}
	if err := d.CreateCollection(ctx, col); err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	index := store.RecordIndex{Generation: "g1", ActiveGen: "g1"}

	first := map[string]any{"id": "rec000000000031", "created": "2026-01-01 00:00:01.000Z"}
	if err := d.CreateRecord(ctx, col["id"].(string), first, index); err != nil {
		t.Fatalf("CreateRecord with current index state: %v", err)
	}

	next := map[string]any{"id": "colguard00000001", "name": "guarded", "type": "base", "indexGen": "g2", "indexSig": ""}
	if err := d.PutCollection(ctx, next, "guarded"); err != nil {
		t.Fatalf("PutCollection: %v", err)
	}

	stale := map[string]any{"id": "rec000000000032", "created": "2026-01-01 00:00:02.000Z"}
	if err := d.CreateRecord(ctx, col["id"].(string), stale, index); !errors.Is(err, store.ErrIndexStateChanged) {
		t.Fatalf("CreateRecord with stale state = %v, want ErrIndexStateChanged", err)
	}
	updated := map[string]any{"id": "rec000000000031", "created": "2026-01-01 00:00:01.000Z"}
	if err := d.PutRecord(ctx, col["id"].(string), first, updated, index); !errors.Is(err, store.ErrIndexStateChanged) {
		t.Fatalf("PutRecord with stale state = %v, want ErrIndexStateChanged", err)
	}
	if err := d.DeleteRecord(ctx, col["id"].(string), "rec000000000031", first, index); !errors.Is(err, store.ErrIndexStateChanged) {
		t.Fatalf("DeleteRecord with stale state = %v, want ErrIndexStateChanged", err)
	}

	if _, err := d.GetRecord(ctx, col["id"].(string), "rec000000000031"); err != nil {
		t.Fatalf("record should remain after rejected write: %v", err)
	}
	current := store.RecordIndex{Generation: "g2", ActiveGen: "g2"}
	if err := d.PutRecord(ctx, col["id"].(string), first, updated, current); err != nil {
		t.Fatalf("PutRecord with current state: %v", err)
	}
}
