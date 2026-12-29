package realtime_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/realtime"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type publishedEvent struct {
	action       string
	collectionID string
	record       map[string]any
}

func newStreamTestStore(t *testing.T) *store.Dynamo {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping realtime consumer integration test")
	}
	ctx := context.Background()
	d, err := store.NewDynamo(ctx, store.DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_rt_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	return d
}

func startConsumer(t *testing.T, d *store.Dynamo, events chan<- publishedEvent) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	return startConsumerWithPublisher(t, d, func(_ context.Context, action, collectionID string, record map[string]any) error {
		events <- publishedEvent{action: action, collectionID: collectionID, record: record}
		return nil
	})
}

func startConsumerWithPublisher(t *testing.T, d *store.Dynamo, publish realtime.Publisher) (context.CancelFunc, <-chan struct{}) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	consumer, err := realtime.NewConsumer(ctx, d, publish, realtime.WithPollInterval(20*time.Millisecond))
	if err != nil {
		cancel()
		t.Fatalf("NewConsumer: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = consumer.Run(ctx)
	}()
	return cancel, done
}

func nextEvent(t *testing.T, events <-chan publishedEvent, timeout time.Duration) publishedEvent {
	t.Helper()
	select {
	case ev := <-events:
		return ev
	case <-time.After(timeout):
		t.Fatal("timed out waiting for stream event")
	}
	return publishedEvent{}
}

func waitCheckpoint(t *testing.T, d *store.Dynamo, shardID string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		seq, err := d.GetStreamCheckpoint(context.Background(), "default", shardID)
		if err == nil && seq != "" {
			return seq
		}
		if time.Now().After(deadline) {
			t.Fatalf("checkpoint not saved: err=%v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConsumerResumesFromCheckpointWithoutReplaying(t *testing.T) {
	d := newStreamTestStore(t)
	ctx := context.Background()
	const cid = "cidrt0000000001"
	shards, err := d.DescribeStreamShards(ctx)
	if err != nil || len(shards) == 0 {
		t.Fatalf("DescribeStreamShards = %v, %v", shards, err)
	}
	shardID := shards[0].ID

	events1 := make(chan publishedEvent, 16)
	cancel1, done1 := startConsumer(t, d, events1)
	rec1 := map[string]any{"id": "recrt0000000001", "created": "2026-01-01 00:00:01.000Z", "title": "first"}
	if err := d.CreateRecord(ctx, cid, rec1, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord first: %v", err)
	}
	ev := nextEvent(t, events1, 5*time.Second)
	if ev.action != "create" || ev.record["title"] != "first" {
		t.Fatalf("first event = %+v", ev)
	}
	checkpoint1 := waitCheckpoint(t, d, shardID)
	cancel1()
	<-done1

	rec2 := map[string]any{"id": "recrt0000000002", "created": "2026-01-01 00:00:02.000Z", "title": "second"}
	if err := d.CreateRecord(ctx, cid, rec2, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord second: %v", err)
	}

	events2 := make(chan publishedEvent, 16)
	cancel2, done2 := startConsumer(t, d, events2)
	defer func() {
		cancel2()
		<-done2
	}()
	ev = nextEvent(t, events2, 5*time.Second)
	if ev.action != "create" || ev.record["title"] != "second" {
		t.Fatalf("resumed event = %+v, want second create (checkpoint %s)", ev, checkpoint1)
	}
	select {
	case extra := <-events2:
		t.Fatalf("checkpoint replay delivered extra event: %+v", extra)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestConsumerRetriesPublishErrorWithoutDroppingBatch(t *testing.T) {
	d := newStreamTestStore(t)
	ctx := context.Background()
	var attempts atomic.Int32
	firstFailure := make(chan struct{}, 1)
	events := make(chan publishedEvent, 8)
	cancel, done := startConsumerWithPublisher(t, d, func(_ context.Context, action, collectionID string, record map[string]any) error {
		if attempts.Add(1) == 1 {
			firstFailure <- struct{}{}
			return errors.New("transient publish failure")
		}
		events <- publishedEvent{action: action, collectionID: collectionID, record: record}
		return nil
	})
	defer func() {
		cancel()
		<-done
	}()

	rec := map[string]any{"id": "recrt0000000003", "created": "2026-01-01 00:00:03.000Z", "title": "retry"}
	if err := d.CreateRecord(ctx, "cidrt0000000002", rec, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}
	select {
	case <-firstFailure:
	case <-time.After(5 * time.Second):
		t.Fatal("publish was not attempted")
	}
	ev := nextEvent(t, events, 5*time.Second)
	if ev.action != "create" || ev.record["title"] != "retry" {
		t.Fatalf("event after retry = %+v", ev)
	}
	if attempts.Load() < 2 {
		t.Fatalf("publish attempts = %d, want at least 2", attempts.Load())
	}
}
