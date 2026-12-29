package store_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func TestStagingGSIEventualConsistency(t *testing.T) {
	testdynamo.StagingOnly(t)
	d := testdynamo.New(t, "dynamo_base_stg_gsi")
	ctx := context.Background()
	const cid = "cidstggsi0000001"
	const count = 25

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, count)
	for i := 0; i < count; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rec := map[string]any{
				"id":      fmt.Sprintf("recstggsi%07d", i),
				"created": fmt.Sprintf("2026-01-01 00:00:%02d.000Z", i),
				"title":   fmt.Sprintf("record-%d", i),
			}
			if err := d.CreateRecord(ctx, cid, rec, store.RecordIndex{}); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("CreateRecord: %v", err)
	}

	immediate, err := d.ListRecords(ctx, cid)
	if err != nil {
		t.Fatalf("immediate ListRecords: %v", err)
	}
	t.Logf("GSI immediate visibility: %d/%d records after %.3fs", len(immediate), count, time.Since(start).Seconds())
	deadline := time.Now().Add(30 * time.Second)
	for {
		records, lerr := d.ListRecords(ctx, cid)
		if lerr != nil {
			t.Fatalf("ListRecords: %v", lerr)
		}
		if len(records) == count {
			t.Logf("GSI eventual visibility: all %d records after %.3fs", count, time.Since(start).Seconds())
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("GSI visibility did not converge: %d/%d after %s", len(records), count, time.Since(start))
		}
		time.Sleep(100 * time.Millisecond)
	}
}
