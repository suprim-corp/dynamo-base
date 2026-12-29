package realtime_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/realtime"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func startStagedConsumer(t *testing.T, d *store.Dynamo, scope string, events chan<- publishedEvent) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	consumer, err := realtime.NewConsumer(ctx, d, func(_ context.Context, action, collectionID string, record map[string]any) error {
		events <- publishedEvent{action: action, collectionID: collectionID, record: record}
		return nil
	},
		realtime.WithInstanceID(scope),
		realtime.WithPollInterval(50*time.Millisecond),
	)
	if err != nil {
		cancel()
		t.Fatalf("NewConsumer(%s): %v", scope, err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = consumer.Run(ctx)
	}()
	return cancel, done
}

func waitScopeCheckpoint(t *testing.T, d *store.Dynamo, scope string, timeout time.Duration) (string, string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		shards, err := d.DescribeStreamShards(context.Background())
		if err == nil {
			for _, shard := range shards {
				seq, cerr := d.GetStreamCheckpoint(context.Background(), scope, shard.ID)
				if cerr == nil && seq != "" {
					return shard.ID, seq
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("checkpoint for scope %s not saved within %s (last err=%v)", scope, timeout, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitStagingShards(t *testing.T, d *store.Dynamo, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		shards, err := d.DescribeStreamShards(context.Background())
		if err == nil && len(shards) > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stream shards not ready within %s: %v", timeout, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestStagingStreamsMultiInstanceAndCheckpointResume(t *testing.T) {
	testdynamo.StagingOnly(t)
	d := testdynamo.New(t, "dynamo_base_stg_stream")
	ctx := context.Background()
	waitStagingShards(t, d, 30*time.Second)
	const cid = "cidstgstream00001"

	eventsA := make(chan publishedEvent, 16)
	eventsB := make(chan publishedEvent, 16)
	cancelA, doneA := startStagedConsumer(t, d, "stg-a", eventsA)
	cancelB, doneB := startStagedConsumer(t, d, "stg-b", eventsB)

	rec1 := map[string]any{"id": "recstg0000000001", "created": "2026-01-01 00:00:01.000Z", "title": "first"}
	if err := d.CreateRecord(ctx, cid, rec1, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord first: %v", err)
	}
	for name, events := range map[string]chan publishedEvent{"stg-a": eventsA, "stg-b": eventsB} {
		ev := nextEvent(t, events, 30*time.Second)
		if ev.action != "create" || ev.record["title"] != "first" {
			t.Fatalf("instance %s first event = %+v", name, ev)
		}
	}
	shardA, cpA := waitScopeCheckpoint(t, d, "stg-a", 30*time.Second)
	shardB, cpB := waitScopeCheckpoint(t, d, "stg-b", 30*time.Second)
	t.Logf("checkpoints: scope stg-a shard=%s seq=%s; scope stg-b shard=%s seq=%s", shardA, cpA, shardB, cpB)
	if cpA == "" || cpB == "" {
		t.Fatal("missing per-instance checkpoints")
	}
	if _, err := d.GetStreamCheckpoint(ctx, "stg-unused", shardA); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unexpected checkpoint for unused scope: %v", err)
	}
	cancelA()
	<-doneA
	cancelB()
	<-doneB

	rec2 := map[string]any{"id": "recstg0000000002", "created": "2026-01-01 00:00:02.000Z", "title": "second"}
	if err := d.CreateRecord(ctx, cid, rec2, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord second: %v", err)
	}
	eventsRestart := make(chan publishedEvent, 16)
	cancel2, done2 := startStagedConsumer(t, d, "stg-a", eventsRestart)
	ev := nextEvent(t, eventsRestart, 30*time.Second)
	if ev.action != "create" || ev.record["title"] != "second" {
		t.Fatalf("resumed event = %+v, want second create", ev)
	}
	select {
	case replay := <-eventsRestart:
		t.Fatalf("checkpoint replayed old event: %+v", replay)
	case <-time.After(750 * time.Millisecond):
	}
	if err := d.DeleteRecord(ctx, cid, "recstg0000000002", rec2, store.RecordIndex{}); err != nil {
		t.Fatalf("DeleteRecord second: %v", err)
	}
	ev = nextEvent(t, eventsRestart, 30*time.Second)
	if ev.action != "delete" || ev.record["title"] != "second" {
		t.Fatalf("delete event = %+v", ev)
	}
	cancel2()
	<-done2
}
