package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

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
	fields := []string{"views", "title", "active"}

	recs := []map[string]any{
		{"id": "rec000000000001", "created": "2026-01-01 00:00:01.000Z", "views": json.Number("10"), "title": "banana", "active": true},
		{"id": "rec000000000002", "created": "2026-01-01 00:00:02.000Z", "views": json.Number("20"), "title": "apple", "active": false},
		{"id": "rec000000000003", "created": "2026-01-01 00:00:03.000Z", "views": json.Number("10"), "title": "cherry", "active": true},
		{"id": "rec000000000004", "created": "2026-01-01 00:00:04.000Z"},
	}
	for _, rec := range recs {
		if err := d.CreateRecord(ctx, cid, rec, fields); err != nil {
			t.Fatalf("CreateRecord %v: %v", rec["id"], err)
		}
	}

	// Sort-index queries include records missing the field (null sorts first).
	asc := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "views asc", asc, "rec000000000004", "rec000000000001", "rec000000000003", "rec000000000002")
	desc := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: false})
	assertIDs(t, "views desc", desc, "rec000000000002", "rec000000000003", "rec000000000001", "rec000000000004")

	eq := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryEq, Field: "title", EqValue: "apple", Ascending: true})
	assertIDs(t, "title eq", eq, "rec000000000002")

	rangeInc := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true,
		Lower: &store.Bound{Value: float64(10), Inclusive: true},
		Upper: &store.Bound{Value: float64(20), Inclusive: false},
	})
	assertIDs(t, "views [10,20)", rangeInc, "rec000000000001", "rec000000000003")

	rangeStrict := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true,
		Lower: &store.Bound{Value: float64(10), Inclusive: false},
	})
	assertIDs(t, "views > 10", rangeStrict, "rec000000000002")

	// Store-level bounds may include null entries; the app layer filters them.
	rangeUpper := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true,
		Upper: &store.Bound{Value: float64(10), Inclusive: true},
	})
	assertIDs(t, "views <= 10", rangeUpper, "rec000000000004", "rec000000000001", "rec000000000003")

	titleRange := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "title", Ascending: true,
		Lower: &store.Bound{Value: "apple", Inclusive: true},
		Upper: &store.Bound{Value: "banana", Inclusive: false},
	})
	assertIDs(t, "title [apple,banana)", titleRange, "rec000000000002")

	titleEqRange := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "title", EqValue: "banana", Ascending: true,
	})
	assertIDs(t, "title eq via sort index", titleEqRange, "rec000000000001")

	impossible := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "views",
		Lower: &store.Bound{Value: float64(20), Inclusive: true},
		Upper: &store.Bound{Value: float64(10), Inclusive: true},
	})
	if len(impossible) != 0 {
		t.Fatalf("impossible range returned %v", recordIDs(impossible))
	}

	// Candidate cursors resume after the candidate, mid-batch.
	firstBatch, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true})
	if err != nil || len(firstBatch.Items) != 4 {
		t.Fatalf("first batch = %d, err = %v", len(firstBatch.Items), err)
	}
	resumed := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true, Cursor: firstBatch.Items[0].Cursor,
	})
	assertIDs(t, "resume after first", resumed, "rec000000000001", "rec000000000003", "rec000000000002")

	allBatch, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, Mode: store.QueryAll, Ascending: true})
	if err != nil || len(allBatch.Items) != 4 {
		t.Fatalf("all batch = %d, err = %v", len(allBatch.Items), err)
	}
	allResumed := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryAll, Ascending: true, Cursor: allBatch.Items[0].Cursor})
	assertIDs(t, "all resume", allResumed, "rec000000000002", "rec000000000003", "rec000000000004")

	if _, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Cursor: "!!not-base64"}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("invalid cursor error = %v, want ErrInvalidCursor", err)
	}
	if _, err := d.QueryRecords(ctx, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Cursor: allBatch.Items[0].Cursor}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("cross-mode cursor error = %v, want ErrInvalidCursor", err)
	}

	// Updating indexed values moves the index entries atomically.
	old := copyRec(recs[0])
	updated := copyRec(recs[0])
	updated["views"] = json.Number("30")
	updated["title"] = "zebra"
	if err := d.PutRecord(ctx, cid, old, updated, fields); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	asc = collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "views asc after update", asc, "rec000000000004", "rec000000000003", "rec000000000002", "rec000000000001")
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryEq, Field: "title", EqValue: "banana"}); len(got) != 0 {
		t.Fatalf("old title index still returns %v", recordIDs(got))
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryEq, Field: "title", EqValue: "zebra"}); len(got) != 1 {
		t.Fatalf("new title index returns %v", recordIDs(got))
	}

	// Deleting a record removes it from index queries.
	if err := d.DeleteRecord(ctx, cid, "rec000000000002", recs[1], fields); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	asc = collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "views asc after delete", asc, "rec000000000004", "rec000000000003", "rec000000000001")
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryEq, Field: "title", EqValue: "apple"}); len(got) != 0 {
		t.Fatalf("deleted record still in eq index: %v", recordIDs(got))
	}

	// Truncating removes records and index entries.
	if err := d.DeleteRecords(ctx, cid); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true}); len(got) != 0 {
		t.Fatalf("records remain after DeleteRecords: %v", recordIDs(got))
	}
}

func TestRebuildAndValidateIndexes(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cididx000000002"

	recs := []map[string]any{
		{"id": "rec000000000011", "created": "2026-01-01 00:00:01.000Z", "views": json.Number("5"), "title": "b", "long": string(make([]byte, 500)), "tags": []any{"x"}},
		{"id": "rec000000000012", "created": "2026-01-01 00:00:02.000Z", "title": "a"},
	}
	for _, rec := range recs {
		if err := d.CreateRecord(ctx, cid, rec, nil); err != nil {
			t.Fatalf("CreateRecord: %v", err)
		}
	}

	// Before rebuild, index queries return nothing.
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views"}); len(got) != 0 {
		t.Fatalf("unexpected index hits before rebuild: %v", recordIDs(got))
	}

	count, err := d.RebuildIndexes(ctx, cid, []string{"views"})
	if err != nil || count != 2 {
		t.Fatalf("RebuildIndexes(views) = %d, %v", count, err)
	}
	got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views", Ascending: true})
	assertIDs(t, "rebuilt views index", got, "rec000000000012", "rec000000000011")

	// Rebuilding with a different field drops the old index entries.
	if _, err := d.RebuildIndexes(ctx, cid, []string{"title"}); err != nil {
		t.Fatalf("RebuildIndexes(title): %v", err)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "views"}); len(got) != 0 {
		t.Fatalf("old views index still present: %v", recordIDs(got))
	}
	got = collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "title", Ascending: true})
	assertIDs(t, "rebuilt title index", got, "rec000000000012", "rec000000000011")

	if err := d.ValidateIndexes(ctx, cid, []string{"long"}); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("ValidateIndexes(long) error = %v, want ErrIndexValueTooLarge", err)
	}
	if err := d.ValidateIndexes(ctx, cid, []string{"tags"}); !errors.Is(err, store.ErrUnsupportedIndexValue) {
		t.Fatalf("ValidateIndexes(tags) error = %v, want ErrUnsupportedIndexValue", err)
	}
	if err := d.ValidateIndexes(ctx, cid, []string{"title"}); err != nil {
		t.Fatalf("ValidateIndexes(title): %v", err)
	}
	if err := d.ValidateIndexes(ctx, cid, nil); err != nil {
		t.Fatalf("ValidateIndexes(nil): %v", err)
	}

	// Rebuild with no fields clears everything.
	if _, err := d.RebuildIndexes(ctx, cid, nil); err != nil {
		t.Fatalf("RebuildIndexes(nil): %v", err)
	}
	if got := collectCandidates(t, d, store.RecordQuery{CollectionID: cid, Mode: store.QueryRange, Field: "title"}); len(got) != 0 {
		t.Fatalf("title index remains after clearing: %v", recordIDs(got))
	}
}
