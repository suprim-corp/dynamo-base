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
	index := RecordIndex{
		Generation: "gen1",
		Fields: []IndexField{
			{Name: "views", Type: "number"},
			{Name: "title", Type: "text"},
		},
	}

	rec1 := map[string]any{"id": "rec000000000021", "created": "2026-01-01 00:00:01.000Z", "views": "1", "title": "x"}
	rec2 := map[string]any{"id": "rec000000000022", "created": "2026-01-01 00:00:02.000Z", "views": "2", "title": "y"}
	rec3 := map[string]any{"id": "rec000000000023", "created": "2026-01-01 00:00:03.000Z"}
	for _, rec := range []map[string]any{rec1, rec2, rec3} {
		if err := d.CreateRecord(ctx, cid, rec, index); err != nil {
			t.Fatalf("CreateRecord: %v", err)
		}
	}
	// rec1/rec2: 2 eq + 2 asc sort + 2 desc sort each; rec3: 2 fields * 2 sorts (nil) only.
	if got := countIndexItems(t, d, cid); got != 16 {
		t.Fatalf("index item count after create = %d, want 16", got)
	}

	updated := map[string]any{"id": rec1["id"], "created": rec1["created"], "views": "9", "title": "x"}
	if err := d.PutRecord(ctx, cid, rec1, updated, index); err != nil {
		t.Fatalf("PutRecord: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 16 {
		t.Fatalf("index item count after update = %d, want 16", got)
	}

	if err := d.DeleteRecord(ctx, cid, rec2["id"].(string), rec2, index); err != nil {
		t.Fatalf("DeleteRecord: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 10 {
		t.Fatalf("index item count after delete = %d, want 10", got)
	}

	if err := d.DeleteRecords(ctx, cid); err != nil {
		t.Fatalf("DeleteRecords: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 0 {
		t.Fatalf("index item count after DeleteRecords = %d, want 0", got)
	}

	// Truncation then re-creation must not leave stale entries behind.
	rec4 := map[string]any{"id": "rec000000000024", "created": "2026-01-01 00:00:04.000Z", "views": "4"}
	if err := d.CreateRecord(ctx, cid, rec4, RecordIndex{}); err != nil {
		t.Fatalf("CreateRecord(rec4): %v", err)
	}
	if _, err := d.RebuildIndexes(ctx, cid, "gen2", []IndexField{{Name: "views", Type: "number"}}); err != nil {
		t.Fatalf("RebuildIndexes(views): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 3 {
		t.Fatalf("index item count after rebuild(views) = %d, want 3", got)
	}
	if _, err := d.RebuildIndexes(ctx, cid, "gen3", []IndexField{{Name: "title", Type: "text"}}); err != nil {
		t.Fatalf("RebuildIndexes(title): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 5 {
		t.Fatalf("index item count after rebuild(title) = %d, want 5 across generations", got)
	}
	if err := d.DeleteIndexGenerationsExcept(ctx, cid, "gen3"); err != nil {
		t.Fatalf("DeleteIndexGenerationsExcept: %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 2 {
		t.Fatalf("index item count after cleanup = %d, want 2", got)
	}
	if _, err := d.RebuildIndexes(ctx, cid, "gen4", nil); err != nil {
		t.Fatalf("RebuildIndexes(nil): %v", err)
	}
	if err := d.DeleteIndexGenerationsExcept(ctx, cid, "gen4"); err != nil {
		t.Fatalf("DeleteIndexGenerationsExcept(nil): %v", err)
	}
	if got := countIndexItems(t, d, cid); got != 0 {
		t.Fatalf("index item count after rebuild(nil) = %d, want 0", got)
	}
}
