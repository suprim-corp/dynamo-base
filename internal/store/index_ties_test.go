package store_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestSortIndexTiesUseCreatedOrderAndDescBounds(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidties000000001"
	index := store.RecordIndex{Generation: testGen, Fields: []store.IndexField{{Name: "views", Type: "number"}}}

	// Record ids are deliberately in the opposite order from created times.
	recs := []map[string]any{
		{"id": "rec000000000009", "created": "2026-01-01 00:00:01.000Z", "views": json.Number("10")},
		{"id": "rec000000000001", "created": "2026-01-01 00:00:02.000Z", "views": json.Number("10")},
		{"id": "rec000000000005", "created": "2026-01-01 00:00:03.000Z", "views": json.Number("5")},
	}
	for _, rec := range recs {
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord %v: %v", rec["id"], err)
		}
	}

	base := store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views"}
	asc := base
	asc.Ascending = true
	assertIDs(t, "asc ties", collectCandidates(t, d, asc),
		"rec000000000005", "rec000000000009", "rec000000000001")
	desc := base
	desc.Ascending = false
	assertIDs(t, "desc ties", collectCandidates(t, d, desc),
		"rec000000000009", "rec000000000001", "rec000000000005")

	descRange := desc
	descRange.Lower = &store.Bound{Value: float64(8), Inclusive: true}
	descRange.Upper = &store.Bound{Value: float64(12), Inclusive: true}
	assertIDs(t, "desc [8,12]", collectCandidates(t, d, descRange), "rec000000000009", "rec000000000001")

	descExclusive := desc
	descExclusive.Lower = &store.Bound{Value: float64(5), Inclusive: false}
	descExclusive.Upper = &store.Bound{Value: float64(10), Inclusive: false}
	assertIDs(t, "desc (5,10)", collectCandidates(t, d, descExclusive))

	descEq := desc
	descEq.EqValue = float64(10)
	assertIDs(t, "desc eq 10", collectCandidates(t, d, descEq), "rec000000000009", "rec000000000001")

	descImpossible := desc
	descImpossible.Lower = &store.Bound{Value: float64(12), Inclusive: true}
	descImpossible.Upper = &store.Bound{Value: float64(8), Inclusive: true}
	if got := collectCandidates(t, d, descImpossible); len(got) != 0 {
		t.Fatalf("impossible desc range returned %v", recordIDs(got))
	}

	descCursor := desc
	first, err := d.QueryRecords(ctx, desc)
	if err != nil || len(first.Items) != 3 {
		t.Fatalf("desc first batch = %d, err = %v", len(first.Items), err)
	}
	descCursor.Cursor = first.Items[0].Cursor
	assertIDs(t, "desc cursor after first", collectCandidates(t, d, descCursor),
		"rec000000000001", "rec000000000005")
}
