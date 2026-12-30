package realtime_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

// TestStagingRestoredTableEnablesStreamAndConsumes runs after the staging
// script restores a backup into a fresh table. Restore leaves stream settings
// disabled and stale checkpoints refer to the old stream, so startup must
// enable a new stream and the consumer must process new records.
func TestStagingRestoredTableEnablesStreamAndConsumes(t *testing.T) {
	testdynamo.StagingOnly(t)
	table := os.Getenv("DYNAMO_BASE_RESTORED_TABLE")
	if table == "" {
		t.Skip("DYNAMO_BASE_RESTORED_TABLE not set; run scripts/aws-staging.sh backup drill")
	}
	ctx := context.Background()
	cfg := testdynamo.Config(t)
	cfg.Table = table
	d, err := store.NewDynamo(ctx, cfg)
	if err != nil {
		t.Fatalf("NewDynamo(restored %s): %v", table, err)
	}
	if collectionName := os.Getenv("DYNAMO_BASE_RESTORED_COLLECTION"); collectionName != "" {
		col, err := d.GetCollection(ctx, collectionName)
		if err != nil {
			t.Fatalf("restored collection %q: %v", collectionName, err)
		}
		cid, _ := col["id"].(string)
		records, err := d.ListRecords(ctx, cid)
		if err != nil || len(records) == 0 {
			t.Fatalf("restored collection %q records = %d, %v; want > 0", collectionName, len(records), err)
		}
		if markerID := os.Getenv("DYNAMO_BASE_RESTORED_RECORD_ID"); markerID != "" {
			if _, err := d.GetRecord(ctx, cid, markerID); err != nil {
				t.Fatalf("restored marker record %s missing: %v", markerID, err)
			}
		}
	}
	if _, err := d.StreamARN(ctx); err != nil {
		t.Fatalf("restored table stream after EnsureTable: %v", err)
	}
	waitStagingShards(t, d, 30*time.Second)
	events := make(chan publishedEvent, 8)
	cancel, done := startStagedConsumer(t, d, "restored-check", events)
	defer func() {
		cancel()
		<-done
	}()
	const cid = "cidrestored00001"
	rec := map[string]any{"id": "recrestored00001", "created": "2026-01-01 00:00:00.000Z", "title": "after-restore"}
	if err := d.CreateRecord(ctx, cid, rec, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord on restored table: %v", err)
	}
	ev := nextEvent(t, events, 30*time.Second)
	if ev.action != "create" || ev.record["title"] != "after-restore" {
		t.Fatalf("restored table stream event = %+v", ev)
	}
}
