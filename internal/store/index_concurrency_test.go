package store_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestRebuildIndexesConcurrentWritesStayConsistent(t *testing.T) {
	d := newTestStore(t)
	ctx := context.Background()
	const cid = "cidconcurrent0001"
	const gen = "genbuild"
	index := store.RecordIndex{
		Generation: gen,
		Fields:     []store.IndexField{{Name: "views", Type: "number"}},
	}

	const n = 30
	recs := make([]map[string]any, 0, n)
	for i := range n {
		rec := map[string]any{
			"id":      fmt.Sprintf("rec%012d", i),
			"created": fmt.Sprintf("2026-01-01 00:00:%02d.000Z", i),
			"views":   json.Number(fmt.Sprint(i)),
		}
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord %d: %v", i, err)
		}
		recs = append(recs, rec)
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := d.RebuildIndexes(ctx, cid, gen, index.Fields); err != nil {
			t.Errorf("RebuildIndexes: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		for i, rec := range recs {
			old := copyRec(rec)
			updated := copyRec(rec)
			updated["views"] = json.Number(fmt.Sprint(1000 + i))
			if err := d.PutRecord(ctx, cid, old, updated, index); err != nil {
				t.Errorf("PutRecord %d: %v", i, err)
				return
			}
		}
	}()
	wg.Wait()

	q := store.RecordQuery{CollectionID: cid, IndexGen: gen, Mode: store.QueryRange, Field: "views", Ascending: true}
	cands := collectCandidates(t, d, q)
	if len(cands) != n {
		t.Fatalf("sort index entries = %d, want %d (stale entries present)", len(cands), n)
	}
	seen := map[string]bool{}
	for _, rec := range cands {
		id := rec["id"].(string)
		if seen[id] {
			t.Fatalf("duplicate candidate %s", id)
		}
		seen[id] = true
		views, _ := rec["views"].(json.Number)
		rawViews, err := views.Int64()
		if err != nil {
			t.Fatalf("views %q: %v", views, err)
		}
		i := int(rawViews) - 1000
		if i < 0 || i >= n {
			t.Fatalf("stale value %s for %s", views, id)
		}
		eq := store.RecordQuery{CollectionID: cid, IndexGen: gen, Mode: store.QueryEq, Field: "views", EqValue: float64(1000 + i)}
		eqCands := collectCandidates(t, d, eq)
		if len(eqCands) != 1 || eqCands[0]["id"] != id {
			t.Fatalf("eq lookup for %s returned %v, want [%s]", views, recordIDs(eqCands), id)
		}
	}
}
