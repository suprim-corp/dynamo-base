package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestIndexedStringSortOrderInBothDirections(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidstr000000001"
	index := store.RecordIndex{
		Generation: testGen,
		Fields:     []store.IndexField{{Name: "code", Type: "text"}},
	}

	values := []string{
		"", "\x00", "\x00\x00", "\x00\x01", "\x00a",
		"a", "a\x00", "b", "z", "é", "你",
	}
	ids := make(map[string]string, len(values))
	for i, val := range values {
		id := fmt.Sprintf("rec%012d", i)
		ids[val] = id
		rec := map[string]any{
			"id":      id,
			"created": fmt.Sprintf("2026-01-01 00:00:%02d.000Z", len(values)-i),
			"code":    val,
		}
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord %q: %v", val, err)
		}
	}

	query := func(ascending bool) []string {
		t.Helper()
		cands := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "code", Ascending: ascending,
		})
		out := make([]string, 0, len(cands))
		for _, rec := range cands {
			out = append(out, rec["code"].(string))
		}
		return out
	}

	sorted := slices.Clone(values)
	slices.Sort(sorted)
	if got := query(true); !slices.Equal(got, sorted) {
		t.Fatalf("ascending values = %q, want %q", got, sorted)
	}
	reversed := slices.Clone(sorted)
	slices.Reverse(reversed)
	if got := query(false); !slices.Equal(got, reversed) {
		t.Fatalf("descending values = %q, want %q", got, reversed)
	}

	for _, val := range values {
		eq := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryEq, Field: "code", EqValue: val,
		})
		assertIDs(t, "eq "+fmt.Sprintf("%q", val), eq, ids[val])
		descEq := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "code", EqValue: val, Ascending: false,
		})
		assertIDs(t, "desc eq "+fmt.Sprintf("%q", val), descEq, ids[val])
	}
}

func TestMaxLengthIndexedStringsFitIndexKeys(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidmax000000001"
	index := store.RecordIndex{
		Generation: testGen,
		Fields:     []store.IndexField{{Name: "code", Type: "text"}},
	}

	values := []string{
		strings.Repeat("\x00", store.MaxIndexedStringLength),
		strings.Repeat("a", store.MaxIndexedStringLength),
		strings.Repeat("é", store.MaxIndexedStringLength/2),
		strings.Repeat("\x00", store.MaxIndexedStringLength/2) + strings.Repeat("é", store.MaxIndexedStringLength/4),
	}
	for i, val := range values {
		if len(val) != store.MaxIndexedStringLength {
			t.Fatalf("test value %d length = %d, want %d", i, len(val), store.MaxIndexedStringLength)
		}
		rec := map[string]any{
			"id":      fmt.Sprintf("rec%012d", i),
			"created": fmt.Sprintf("2026-01-01 00:00:%02d.000Z", i),
			"code":    val,
		}
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord value %d: %v", i, err)
		}
	}
	if err := d.ValidateIndexes(ctx, cid, index.Fields); err != nil {
		t.Fatalf("ValidateIndexes: %v", err)
	}
	for _, ascending := range []bool{true, false} {
		cands := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "code", Ascending: ascending,
		})
		if len(cands) != len(values) {
			t.Fatalf("range ascending=%v returned %d records, want %d", ascending, len(cands), len(values))
		}
	}
	for i, val := range values {
		cands := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryEq, Field: "code", EqValue: val,
		})
		assertIDs(t, fmt.Sprintf("eq value %d", i), cands, fmt.Sprintf("rec%012d", i))
	}
}

func TestIndexedNonASCIIRecordIDsRoundTrip(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "ciduni000000001"
	index := store.RecordIndex{
		Generation: testGen,
		Fields:     []store.IndexField{{Name: "title", Type: "text"}},
	}
	records := []struct {
		id     string
		title  string
		create string
	}{
		{"é000000000000", "beta", "2026-01-01 00:00:02.000Z"},
		{"你000000000000", "alpha", "2026-01-01 00:00:01.000Z"},
	}
	for _, r := range records {
		rec := map[string]any{"id": r.id, "created": r.create, "title": r.title}
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord %q: %v", r.id, err)
		}
	}
	if err := d.ValidateIndexes(ctx, cid, index.Fields); err != nil {
		t.Fatalf("ValidateIndexes: %v", err)
	}
	for _, ascending := range []bool{true, false} {
		cands := collectCandidates(t, d, store.RecordQuery{
			CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "title", Ascending: ascending,
		})
		want := []string{"你000000000000", "é000000000000"}
		if !ascending {
			want = []string{"é000000000000", "你000000000000"}
		}
		assertIDs(t, fmt.Sprintf("sort ascending=%v", ascending), cands, want...)
	}
	cands := collectCandidates(t, d, store.RecordQuery{
		CollectionID: cid, IndexGen: testGen, Mode: store.QueryRange, Field: "title", EqValue: "beta",
	})
	assertIDs(t, "eq beta non-ASCII id", cands, "é000000000000")
}

func TestValidateIndexesUsesRealGenerationLength(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidbig000000002"
	// 410-byte field name + 400-byte NUL value: eq pk is 2051 bytes with a
	// real 15-byte generation and 2044 bytes with the old 8-byte "validate".
	field := strings.Repeat("f", 410)
	value := strings.Repeat("\x00", store.MaxIndexedStringLength)
	rec := map[string]any{
		"id":      "rec000000000001",
		"created": "2026-01-01 00:00:01.000Z",
		field:     value,
	}
	if err := d.CreateRecord(ctx, cid, rec, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord raw: %v", err)
	}
	fields := []store.IndexField{{Name: field, Type: "text"}}
	if err := d.ValidateIndexes(ctx, cid, fields); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("ValidateIndexes error = %v, want ErrIndexValueTooLarge", err)
	}
	if _, err := d.RebuildIndexes(ctx, cid, "000000000000000", fields); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("RebuildIndexes error = %v, want ErrIndexValueTooLarge", err)
	}
}

func TestIndexKeysRejectOversizedEncodedKeys(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidbig000000001"
	field := strings.Repeat("f", 500)
	value := strings.Repeat("\x00", store.MaxIndexedStringLength)
	created := "2026-01-01 00:00:01.000Z"

	raw := map[string]any{"id": "rec000000000001", "created": created, field: value}
	if err := d.CreateRecord(ctx, cid, raw, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord raw: %v", err)
	}
	fields := []store.IndexField{{Name: field, Type: "text"}}
	if err := d.ValidateIndexes(ctx, cid, fields); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("ValidateIndexes error = %v, want ErrIndexValueTooLarge", err)
	}

	indexed := map[string]any{"id": "rec000000000002", "created": created, field: value}
	index := store.RecordIndex{Generation: testGen, Fields: fields}
	if err := d.CreateRecord(ctx, cid, indexed, index); !errors.Is(err, store.ErrIndexValueTooLarge) {
		t.Fatalf("CreateRecord error = %v, want ErrIndexValueTooLarge", err)
	}
	if _, err := d.GetRecord(ctx, cid, "rec000000000002"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rejected record was stored: %v", err)
	}
}
