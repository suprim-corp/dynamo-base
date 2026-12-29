package store

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func newRawStore(t *testing.T) *Dynamo {
	t.Helper()
	endpoint := os.Getenv("DYNAMO_BASE_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMO_BASE_ENDPOINT not set; skipping DynamoDB integration test")
	}
	d, err := NewDynamo(context.Background(), DynamoConfig{
		Table:    fmt.Sprintf("dynamo_base_cleanup_%d", time.Now().UnixNano()),
		Region:   "us-east-1",
		Endpoint: endpoint,
	})
	if err != nil {
		t.Fatalf("NewDynamo: %v", err)
	}
	return d
}

func countIndexItems(t *testing.T, d *Dynamo, cid string) int {
	t.Helper()
	prefixes := indexScopePrefixes(cid)
	values := map[string]types.AttributeValue{}
	conds := make([]string, 0, len(prefixes))
	for i, prefix := range prefixes {
		ph := fmt.Sprintf(":p%d", i)
		conds = append(conds, "begins_with(#pk, "+ph+")")
		values[ph] = sAttr(prefix)
	}
	out, err := d.client.Scan(context.Background(), &dynamodb.ScanInput{
		TableName:                 aws.String(d.table),
		ConsistentRead:            aws.Bool(true),
		FilterExpression:          aws.String(strings.Join(conds, " OR ")),
		ExpressionAttributeNames:  map[string]string{"#pk": "pk"},
		ExpressionAttributeValues: values,
	})
	if err != nil {
		t.Fatalf("scan index items: %v", err)
	}
	return len(out.Items)
}

func TestIndexEntriesAreCleanedUp(t *testing.T) {
	d := newRawStore(t)
	ctx := context.Background()
	const cid = "cidcleanup000001"
	fields := []string{"views", "title"}

	rec1 := map[string]any{"id": "rec000000000021", "created": "2026-01-01 00:00:01.000Z", "views": "1", "title": "x"}
	rec2 := map[string]any{"id": "rec000000000022", "created": "2026-01-01 00:00:02.000Z", "views": "2", "title": "y"}
	rec3 := map[string]any{"id": "rec000000000023", "created": "2026-01-01 00:00:03.000Z"}
	for _, rec := range []map[string]any{rec1, rec2, rec3} {
		if err := d.CreateRecord(ctx, cid, rec, fields); err != nil {
			t.Fatalf("CreateRecord: %v", err)
		}
	}
	// rec1/rec2: 2 eq + 2 sort each; rec3: 2 sort (nil) only.
	if got := countIndexItems(t, d, cid); got != 10 {
		t.Fatalf("index item count after create = %d, want 10", got)
	}

	updated := map[string]any{"id": rec1["id"], "created": rec1["created"], "views": "9", "title": "x"}
	if err := d.PutRecord(ctx, cid, rec1, updated, fields); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 10 {
		t.Fatalf("index item count after update = %d, want 10", got)
	}

	if err := d.DeleteRecord(ctx, cid, rec2["id"].(string), rec2, fields); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 6 {
		t.Fatalf("index item count after delete = %d, want 6", got)
	}

	if err := d.DeleteRecords(ctx, cid); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 0 {
		t.Fatalf("index item count after DeleteRecords = %d, want 0", got)
	}

	// Truncation then re-creation must not leave stale entries behind.
	rec4 := map[string]any{"id": "rec000000000024", "created": "2026-01-01 00:00:04.000Z", "views": "4"}
	if err := d.CreateRecord(ctx, cid, rec4, nil); err != nil {
		t.Fatalf("CreateRecord(rec4): %v", err)
	}
	if _, err := d.RebuildIndexes(ctx, cid, []string{"views"}); err != nil {
		t.Fatalf("RebuildIndexes(views): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 2 {
		t.Fatalf("index item count after rebuild(views) = %d, want 2", got)
	}
	if _, err := d.RebuildIndexes(ctx, cid, []string{"title"}); err != nil {
		t.Fatalf("RebuildIndexes(title): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 1 {
		t.Fatalf("index item count after rebuild(title) = %d, want 1", got)
	}
	if _, err := d.RebuildIndexes(ctx, cid, nil); err != nil {
		t.Fatalf("RebuildIndexes(nil): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 0 {
		t.Fatalf("index item count after rebuild(nil) = %d, want 0", got)
	}
}
