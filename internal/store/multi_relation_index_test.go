package store_test

import (
	"context"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestMultiRelationIndexValuesQueryIndependently(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidmultirel00001"
	index := store.RecordIndex{Generation: "gen1", Fields: []store.IndexField{{Name: "tags", Type: "relation", Multi: true}}}
	rec := map[string]any{"id": "rec000000000031", "created": "2026-01-01 00:00:01.000Z", "tags": []any{"tag00000000001", "tag00000000002"}}
	if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
		t.Fatal(err)
	}
	for _, tag := range []string{"tag00000000001", "tag00000000002"} {
		got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: "gen1", Mode: store.QueryEq, Field: "tags", EqValue: tag, Ascending: true})
		assertIDs(t, "tag "+tag, got, rec["id"].(string))
	}
	updated := map[string]any{"id": rec["id"], "created": rec["created"], "tags": []any{"tag00000000002", "tag00000000003"}}
	if err := d.PutRecord(ctx, cid, rec, updated, index); err != nil {
		t.Fatal(err)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: "gen1", Mode: store.QueryEq, Field: "tags", EqValue: "tag00000000001", Ascending: true}); len(got) != 0 {
		t.Fatalf("removed tag still indexed: %v", got)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, IndexGen: "gen1", Mode: store.QueryEq, Field: "tags", EqValue: "tag00000000003", Ascending: true}); len(got) != 1 {
		t.Fatalf("new tag candidates = %v", got)
	}
}
