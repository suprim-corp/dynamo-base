package realtime

import (
	"encoding/json"
	"time"
)

// encodeEMFMetrics builds a CloudWatch Embedded Metric Format log line so the
// consumer can emit lag, throughput and error metrics without extra IAM
// permissions or PutMetricData calls.
func encodeEMFMetrics(namespace, table string, records, pollErrors, shards int, maxLagSeconds float64, now time.Time) ([]byte, error) {
	doc := map[string]any{
		"_aws": map[string]any{
			"Timestamp": now.UnixMilli(),
			"CloudWatchMetrics": []any{
				map[string]any{
					"Namespace":  namespace,
					"Dimensions": []any{[]string{"Table"}},
					"Metrics": []any{
						map[string]any{"Name": "RecordsProcessed", "Unit": "Count"},
						map[string]any{"Name": "PollErrors", "Unit": "Count"},
						map[string]any{"Name": "StreamLagSeconds", "Unit": "Seconds"},
						map[string]any{"Name": "ActiveShards", "Unit": "Count"},
					},
				},
			},
		},
		"Table":            table,
		"RecordsProcessed": records,
		"PollErrors":       pollErrors,
		"StreamLagSeconds": maxLagSeconds,
		"ActiveShards":     shards,
	}
	return json.Marshal(doc)
}
