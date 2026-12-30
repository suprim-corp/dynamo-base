package realtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func pollUntilTitle(t *testing.T, c *Consumer, events <-chan string, want string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case got := <-events:
			if got == want {
				return
			}
		default:
		}
		if err := c.pollOnce(context.Background()); err != nil {
			t.Fatalf("pollOnce: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for stream event %q", want)
}

func TestCheckpointTimestampWiring(t *testing.T) {
	d := testdynamo.New(t, "dynamo_base_rt_checkpoint")
	ctx := context.Background()
	const scope = "checkpoint-wiring"
	const cid = "cidwire00000001"

	events := make(chan string, 16)
	publish := func(_ context.Context, _, _ string, record map[string]any) error {
		title, _ := record["title"].(string)
		events <- title
		return nil
	}
	consumer, err := NewConsumer(ctx, d, publish, WithInstanceID(scope), WithPollInterval(20*time.Millisecond))
	if err != nil {
		t.Fatalf("NewConsumer: %v", err)
	}
	consumer.putCheckpoint = func(context.Context, string, string, string) error {
		return errors.New("forced checkpoint failure")
	}
	if err := d.CreateRecord(ctx, cid, map[string]any{
		"id": "recwire00000001", "created": "2026-01-01 00:00:01.000Z", "title": "before-failure",
	}, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord first: %v", err)
	}
	pollUntilTitle(t, consumer, events, "before-failure")
	for shard, cursor := range consumer.shards {
		if !cursor.checkpointAt.IsZero() {
			t.Fatalf("checkpointAt set on shard %s after failed save: %v", shard, cursor.checkpointAt)
		}
	}

	consumer.putCheckpoint = d.PutStreamCheckpoint
	if err := d.CreateRecord(ctx, cid, map[string]any{
		"id": "recwire00000002", "created": "2026-01-01 00:00:02.000Z", "title": "after-success",
	}, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord second: %v", err)
	}
	pollUntilTitle(t, consumer, events, "after-success")
	savedShard := ""
	var saved *shardCursor
	for shard, cursor := range consumer.shards {
		if !cursor.checkpointAt.IsZero() {
			savedShard, saved = shard, cursor
			break
		}
	}
	if saved == nil {
		t.Fatal("checkpointAt not recorded after successful checkpoint save")
	}
	seq, updated, err := d.GetStreamCheckpointState(ctx, scope, savedShard)
	if err != nil {
		t.Fatalf("GetStreamCheckpointState: %v", err)
	}
	if seq == "" || seq != saved.checkpoint {
		t.Fatalf("cursor checkpoint = %q, persisted seq = %q", saved.checkpoint, seq)
	}
	if updated.IsZero() || saved.checkpointAt.Sub(updated).Abs() > 10*time.Second {
		t.Fatalf("cursor checkpointAt = %v, persisted updated = %v", saved.checkpointAt, updated)
	}

	// A restarted consumer must load the persisted checkpoint time into its
	// cursor during discovery.
	restarted, err := NewConsumer(ctx, d, publish, WithInstanceID(scope))
	if err != nil {
		t.Fatalf("restarted NewConsumer: %v", err)
	}
	reloaded := restarted.shards[savedShard]
	if reloaded == nil || reloaded.checkpointAt.IsZero() {
		t.Fatalf("restarted cursor missing checkpointAt: %+v", reloaded)
	}
	if reloaded.checkpoint != saved.checkpoint {
		t.Fatalf("restarted checkpoint = %q, want %q", reloaded.checkpoint, saved.checkpoint)
	}
}
