package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestRebuildAndValidateIndexes(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cididx000000002"

	recs := []map[string]any{
		{"id": "rec000000000011", "created": "2026-01-01 00:00:01.000Z", "views": json.Number("5"), "title": "b", "long": string(make([]byte, 500)), "tags": []any{"x"}},
		{"id": "rec000000000012", "created": "2026-01-01 00:00:02.000Z", "title": "a"},
	}
	for _, rec := range recs {
		if err := d.CreateRecord(ctx, cid, rec, store.RecordIndex{}); err != nil {
			t.Fatalf("CreateRecord: %v", err)
		}
	}

	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views"}); len(got) != 0 {
		t.Fatalf("unexpected index hits before rebuild: %v", recordIDs(got))
	}

	count, err := d.RebuildIndexes(ctx, cid, testGen, []store.IndexField{{Name: "views", Type: "number"}})
	if err != nil || count != 2 {
		t.Fatalf("RebuildIndexes(views) = %d, %v", count, err)
	}
	got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "rebuilt views index", got, "rec000000000012", "rec000000000011")

	// A new generation leaves the previous generation untouched until cleanup.
	const gen2 = "gen2"
	if _, err := d.RebuildIndexes(ctx, cid, gen2, []store.IndexField{{Name: "title", Type: "text"}}); err != nil {
		t.Fatalf("RebuildIndexes(title): %v", err)
	}
	got = collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: gen2, Mode: store.QueryRange, Field: "title", Ascending: true})
	assertIDs(t, "rebuilt title index", got, "rec000000000012", "rec000000000011")
	got = collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "old generation still intact", got, "rec000000000012", "rec000000000011")
	if err := d.DeleteIndexGenerationsExcept(ctx, cid, gen2); err != nil {
		t.Fatalf("DeleteIndexGenerationsExcept: %v", err)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views"}); len(got) != 0 {
		t.Fatalf("old generation remains after cleanup: %v", recordIDs(got))
	}

	// Type-aware encoding coerces numeric strings for number fields.
	const gen3 = "gen3"
	if _, err := d.RebuildIndexes(ctx, cid, gen3, []store.IndexField{{Name: "views", Type: "number"}}); err != nil {
		t.Fatalf("RebuildIndexes(gen3): %v", err)
	}
	if err := d.ValidateIndexes(ctx, cid, []store.IndexField{{Name: "long", Type: "text"}}); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("ValidateIndexes(long) error = %v, want ErrIndexValueTooLarge", err)
	}
	if err := d.ValidateIndexes(ctx, cid, []store.IndexField{{Name: "tags", Type: "select"}}); !errors.Is(err, store.ErrUnsupportedIndexValue) {
		t.Fatalf("ValidateIndexes(tags) error = %v, want ErrUnsupportedIndexValue", err)
	}
	if err := d.ValidateIndexes(ctx, cid, []store.IndexField{{Name: "views", Type: "number"}}); err != nil {
		t.Fatalf("ValidateIndexes(views): %v", err)
	}
	gen3Index := store.RecordIndex{Generation: gen3, Fields: []store.IndexField{{Name: "views", Type: "number"}}}
	legacy := map[string]any{"id": "rec000000000013", "created": "2026-01-01 00:00:03.000Z", "views": "7"}
	if err := d.CreateRecord(ctx, cid, legacy, gen3Index); err != nil {
		t.Fatalf("CreateRecord legacy: %v", err)
	}
	eqLegacy := store.RecordQuery{CollectionID: cid, IndexGen: gen3, Mode: store.QueryEq, Field: "views", EqValue: float64(7)}
	if got := collectCandidates(t, d, eqLegacy); len(got) != 1 {
		t.Fatalf("numeric string value not found through number index: %v", recordIDs(got))
	}

	if err := d.ValidateIndexes(ctx, cid, nil); err != nil {
		t.Fatalf("ValidateIndexes(nil): %v", err)
	}
	if _, err := d.RebuildIndexes(ctx, cid, "gen4", nil); err != nil {
		t.Fatalf("RebuildIndexes(nil): %v", err)
	}
}
