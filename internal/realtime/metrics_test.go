package realtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/realtime"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type failOnceWriter struct {
	mu     sync.Mutex
	failed bool
	inner  lockedBuffer
}

func (w *failOnceWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.failed {
		w.failed = true
		return 0, errors.New("simulated write failure")
	}
	return w.inner.Write(p)
}

func (w *failOnceWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.inner.String()
}

func TestConsumerEmitsEMFMetrics(t *testing.T) {
	d := newStreamTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var writer failOnceWriter
	events := make(chan publishedEvent, 8)
	consumer, err := realtime.NewConsumer(ctx, d, func(_ context.Context, action, collectionID string, record map[string]any) error {
		events <- publishedEvent{action: action, collectionID: collectionID, record: record}
		return nil
	},
		realtime.WithPollInterval(10*time.Millisecond),
		realtime.WithMetricsNamespace("DynamoBaseTest"),
		realtime.WithMetricsInterval(15*time.Millisecond),
		realtime.WithMetricsWriter(&writer),
	)
	if err != nil {
		t.Fatalf("NewConsumer: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = consumer.Run(ctx)
	}()
	rec := map[string]any{"id": "recmetrics000001", "created": "2026-01-01 00:00:01.000Z", "title": "metrics"}
	if err := d.CreateRecord(ctx, "cidmetrics000001", rec, store.RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}
	nextEvent(t, events, 10*time.Second)

	deadline := time.Now().Add(10 * time.Second)
	var line string
	for time.Now().Before(deadline) {
		for _, candidate := range strings.Split(strings.TrimSpace(writer.String()), "\n") {
			if strings.Contains(candidate, "RecordsProcessed") && strings.Contains(candidate, "DynamoBaseTest") {
				line = candidate
				break
			}
		}
		if line != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	<-done
	if line == "" {
		t.Fatalf("no EMF metrics emitted; output=%q", writer.String())
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(line), &doc); err != nil {
		t.Fatalf("decode metric line %q: %v", line, err)
	}
	if doc["Table"] != d.TableName() {
		t.Fatalf("metric table = %v, want %s", doc["Table"], d.TableName())
	}
	if records, _ := doc["RecordsProcessed"].(float64); records < 1 {
		t.Fatalf("metric retained no processed records after write failure: %s", line)
	}
	if _, ok := doc["StreamLagSeconds"]; !ok {
		t.Fatalf("metric missing StreamLagSeconds: %s", line)
	}
}
