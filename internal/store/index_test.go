package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const testGen = "gen1"

func collectCandidates(t *testing.T, d *store.Dynamo, q store.RecordQuery) []map[string]any {
	t.Helper()
	var out []map[string]any
	cursor := q.Cursor
	for {
		query := q
		query.Cursor = cursor
		batch, err := d.QueryRecords(context.Background(), query)
		if err != nil {
			t.Fatalf("QueryRecords(%+v): %v", q, err)
		}
		for _, cand := range batch.Items {
			out = append(out, cand.Record)
		}
		if batch.NextCursor == "" {
			break
		}
		cursor = batch.NextCursor
	}
	return out
}

func recordIDs(records []map[string]any) []string {
	out := make([]string, 0, len(records))
	for _, rec := range records {
		out = append(out, rec["id"].(string))
	}
	return out
}

func assertIDs(t *testing.T, label string, records []map[string]any, want ...string) {
	t.Helper()
	got := recordIDs(records)
	if len(got) != len(want) {
		t.Fatalf("%s ids = %v, want %v", label, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s ids = %v, want %v", label, got, want)
		}
	}
}

func copyRec(rec map[string]any) map[string]any {
	out := make(map[string]any, len(rec))
	for k, v := range rec {
		out[k] = v
	}
	return out
}

func TestIndexLifecycleAndQueries(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cididx000000001"
	index := store.RecordIndex{
		Generation: testGen,
		Fields: []store.IndexField{
			{Name: "views", Type: "number"},
			{Name: "title", Type: "text"},
			{Name: "active", Type: "bool"},
		},
	}
	q := func(mode store.QueryMode, field string) store.RecordQuery {
		return store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: mode, Field: field, Ascending: true}
	}

	recs := []map[string]any{
		{"id": "rec000000000001", "created": "2026-01-01 00:00:01.000Z", "views": json.Number("10"), "title": "banana", "active": true},
		{"id": "rec000000000002", "created": "2026-01-01 00:00:02.000Z", "views": json.Number("20"), "title": "apple", "active": false},
		{"id": "rec000000000003", "created": "2026-01-01 00:00:03.000Z", "views": json.Number("10"), "title": "cherry", "active": true},
		{"id": "rec000000000004", "created": "2026-01-01 00:00:04.000Z"},
	}
	for _, rec := range recs {
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord %v: %v", rec["id"], err)
		}
	}

	assertIDs(t, "views asc", collectCandidates(t, d, q(store.QueryRange, "views")),
		"rec000000000004", "rec000000000001", "rec000000000003", "rec000000000002")
	descQ := q(store.QueryRange, "views")
	descQ.Ascending = false
	assertIDs(t, "views desc", collectCandidates(t, d, descQ),
		"rec000000000002", "rec000000000003", "rec000000000001", "rec000000000004")
	eqQ := q(store.QueryEq, "title")
	eqQ.EqValue = "apple"
	assertIDs(t, "title eq", collectCandidates(t, d, eqQ), "rec000000000002")
	rangeInc := q(store.QueryRange, "views")
	rangeInc.Lower = &store.Bound{Value: float64(10), Inclusive: true}
	rangeInc.Upper = &store.Bound{Value: float64(20), Inclusive: false}
	assertIDs(t, "views [10,20)", collectCandidates(t, d, rangeInc), "rec000000000001", "rec000000000003")
	rangeStrict := q(store.QueryRange, "views")
	rangeStrict.Lower = &store.Bound{Value: float64(10), Inclusive: false}
	assertIDs(t, "views > 10", collectCandidates(t, d, rangeStrict), "rec000000000002")
	rangeUpper := q(store.QueryRange, "views")
	rangeUpper.Upper = &store.Bound{Value: float64(10), Inclusive: true}
	assertIDs(t, "views <= 10", collectCandidates(t, d, rangeUpper),
		"rec000000000004", "rec000000000001", "rec000000000003")
	titleRange := q(store.QueryRange, "title")
	titleRange.Lower = &store.Bound{Value: "apple", Inclusive: true}
	titleRange.Upper = &store.Bound{Value: "banana", Inclusive: false}
	assertIDs(t, "title [apple,banana)", collectCandidates(t, d, titleRange), "rec000000000002")
	titleEqRange := q(store.QueryRange, "title")
	titleEqRange.EqValue = "banana"
	assertIDs(t, "title eq via sort index", collectCandidates(t, d, titleEqRange), "rec000000000001")
	impossible := q(store.QueryRange, "views")
	impossible.Lower = &store.Bound{Value: float64(20), Inclusive: true}
	impossible.Upper = &store.Bound{Value: float64(10), Inclusive: true}
	if got := collectCandidates(t, d, impossible); len(got) != 0 {
		t.Fatalf("impossible range returned %v", recordIDs(got))
	}

	firstBatch, err := d.QueryRecords(ctx, q(store.QueryRange, "views"))
	if err != nil || len(firstBatch.Items) != 4 {
		t.Fatalf("first batch = %d, err = %v", len(firstBatch.Items), err)
	}
	resumeQ := q(store.QueryRange, "views")
	resumeQ.Cursor = firstBatch.Items[0].Cursor
	assertIDs(t, "resume after first", collectCandidates(t, d, resumeQ),
		"rec000000000001", "rec000000000003", "rec000000000002")
	allBatch, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, Mode: store.QueryAll, Ascending: true})
	if err != nil || len(allBatch.Items) != 4 {
		t.Fatalf("all batch = %d, err = %v", len(allBatch.Items), err)
	}
	allResumed := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryAll, Ascending: true, Cursor: allBatch.Items[0].Cursor})
	assertIDs(t, "all resume", allResumed, "rec000000000002", "rec000000000003", "rec000000000004")
	if _, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views", Cursor: "!!not-base64"}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("invalid cursor error = %v, want ErrInvalidCursor", err)
	}
	if _, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "views", Cursor: allBatch.Items[0].Cursor}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("cross-mode cursor error = %v, want ErrInvalidCursor", err)
	}

	old := copyRec(recs[0])
	updated := copyRec(recs[0])
	updated["views"] = json.Number("30")
	updated["title"] = "zebra"
	if err := d.PutRecord(ctx, cid, old, updated, index); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	assertIDs(t, "views asc after update", collectCandidates(t, d, q(store.QueryRange, "views")),
		"rec000000000004", "rec000000000003", "rec000000000002", "rec000000000001")
	oldTitle := q(store.QueryEq, "title")
	oldTitle.EqValue = "banana"
	if got := collectCandidates(t, d, oldTitle); len(got) != 0 {
		t.Fatalf("old title index still returns %v", recordIDs(got))
	}
	newTitle := q(store.QueryEq, "title")
	newTitle.EqValue = "zebra"
	if got := collectCandidates(t, d, newTitle); len(got) != 1 {
		t.Fatalf("new title index returns %v", recordIDs(got))
	}

	if err := d.DeleteRecord(ctx, cid, "rec000000000002", recs[1], index); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	assertIDs(t, "views asc after delete", collectCandidates(t, d, q(store.QueryRange, "views")),
		"rec000000000004", "rec000000000003", "rec000000000001")
	appleQ := q(store.QueryEq, "title")
	appleQ.EqValue = "apple"
	if got := collectCandidates(t, d, appleQ); len(got) != 0 {
		t.Fatalf("deleted record still in eq index: %v", recordIDs(got))
	}

	if err := d.DeleteRecords(ctx, cid); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if got := collectCandidates(t, d, q(store.QueryRange, "views")); len(got) != 0 {
		t.Fatalf("records remain after DeleteRecords: %v", recordIDs(got))
	}
}
