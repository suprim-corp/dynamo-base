package realtime

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEncodeEMFMetrics(t *testing.T) {
	now := time.Unix(1700000000, 123000000)
	data, err := encodeEMFMetrics("DynamoBase", "table1", 3, 1, 2, 1.25, now)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("decode EMF JSON: %v", err)
	}
	if doc["Table"] != "table1" || doc["RecordsProcessed"] != float64(3) || doc["PollErrors"] != float64(1) ||
		doc["StreamLagSeconds"] != float64(1.25) || doc["ActiveShards"] != float64(2) {
		t.Fatalf("unexpected EMF doc: %s", data)
	}
	awsDoc, ok := doc["_aws"].(map[string]any)
	if !ok {
		t.Fatalf("missing _aws block: %s", data)
	}
	metrics, ok := awsDoc["CloudWatchMetrics"].([]any)
	if !ok || len(metrics) != 1 {
		t.Fatalf("bad CloudWatchMetrics: %s", data)
	}
	entry := metrics[0].(map[string]any)
	if entry["Namespace"] != "DynamoBase" {
		t.Fatalf("namespace = %v", entry["Namespace"])
	}
	if ts, ok := awsDoc["Timestamp"].(float64); !ok || ts != float64(now.UnixMilli()) {
		t.Fatalf("timestamp = %v", awsDoc["Timestamp"])
	}
}
