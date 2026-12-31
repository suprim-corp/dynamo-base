package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func TestSettingsPersistence(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	if _, err := d.GetSettings(ctx); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetSettings before save = %v, want ErrNotFound", err)
	}
	want := map[string]any{
		"cors": map[string]any{"allowedOrigins": []any{"https://app.example.com"}, "allowCredentials": true},
		"logs": map[string]any{"retentionDays": float64(14)},
	}
	if err := d.PutSettings(ctx, want); err != nil {
		t.Fatalf("PutSettings: %v", err)
	}
	got, err := d.GetSettings(ctx)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	cors := got["cors"].(map[string]any)
	if cors["allowCredentials"] != true {
		t.Fatalf("settings = %v", got)
	}
	got, rev, err := d.GetSettingsWithRev(ctx)
	if err != nil || rev == "" || got["cors"] == nil {
		t.Fatalf("GetSettingsWithRev = %v rev=%q err=%v", got, rev, err)
	}
	entry := map[string]any{"id": "audit_1", "level": "info", "message": "settings changed"}
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	if err := d.PutSettingsWithLog(ctx, map[string]any{"logs": map[string]any{"retentionDays": float64(5)}}, entry, now, now.Add(time.Hour), "wrong-rev"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("PutSettingsWithLog wrong rev = %v, want ErrConflict", err)
	}
	if err := d.PutSettingsWithLog(ctx, map[string]any{"logs": map[string]any{"retentionDays": float64(5)}}, entry, now, now.Add(time.Hour), rev); err != nil {
		t.Fatalf("PutSettingsWithLog correct rev: %v", err)
	}
	got, err = d.GetSettings(ctx)
	if err != nil || got["logs"] == nil {
		t.Fatalf("updated settings = %v err=%v", got, err)
	}
	logs, err := d.QueryLogs(ctx, store.LogQuery{From: now.Add(-time.Minute), To: now.Add(time.Minute), Limit: 10})
	if err != nil || len(logs.Items) != 1 || logs.Items[0]["message"] != "settings changed" {
		t.Fatalf("audit log = %v err=%v", logs, err)
	}
	raw := testdynamo.RawClient(t)
	if _, err := raw.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.TableName()),
		Key: map[string]types.AttributeValue{
			"pk": &types.AttributeValueMemberS{Value: "settings#singleton"},
			"sk": &types.AttributeValueMemberS{Value: "meta"},
		},
		UpdateExpression:         aws.String("REMOVE #rev"),
		ExpressionAttributeNames: map[string]string{"#rev": "rev"},
	}); err != nil {
		t.Fatalf("remove settings rev: %v", err)
	}
	legacyData, legacyRev, err := d.GetSettingsWithRev(ctx)
	if err != nil || legacyData == nil || legacyRev != "" {
		t.Fatalf("legacy settings = %v rev=%q err=%v", legacyData, legacyRev, err)
	}
	legacyEntry := map[string]any{"id": "audit_2", "level": "info", "message": "legacy updated"}
	if err := d.PutSettingsWithLog(ctx, map[string]any{"logs": map[string]any{"retentionDays": float64(9)}}, legacyEntry, now, now.Add(time.Hour), ""); err != nil {
		t.Fatalf("PutSettingsWithLog legacy item: %v", err)
	}
	if err := d.PutSettings(ctx, map[string]any{}); err != nil {
		t.Fatalf("PutSettings empty: %v", err)
	}
	got, err = d.GetSettings(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty settings = %v err=%v", got, err)
	}
}

func TestLogsQueriesPaginationAndTTL(t *testing.T) {
	d := newAuthTokenStore(t)
	ctx := context.Background()
	day1 := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	entries := []struct {
		at     time.Time
		id     string
		level  string
		msg    string
		expiry time.Time
	}{
		{day1, "log_a", "info", "first", day1.Add(30 * 24 * time.Hour)},
		{day1.Add(time.Hour), "log_b", "error", "second", day1.Add(31 * 24 * time.Hour)},
		{day1.Add(25 * time.Hour), "log_c", "info", "third", day1.Add(32 * 24 * time.Hour)},
	}
	for _, e := range entries {
		entry := map[string]any{
			"id": e.id, "created": e.at.Format(time.RFC3339Nano),
			"level": e.level, "message": e.msg,
		}
		if err := d.PutLog(ctx, entry, e.at, e.expiry); err != nil {
			t.Fatalf("PutLog(%s): %v", e.id, err)
		}
	}
	from := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	page, err := d.QueryLogs(ctx, store.LogQuery{From: from, To: to, Limit: 2})
	if err != nil {
		t.Fatalf("QueryLogs page1: %v", err)
	}
	if len(page.Items) != 2 || page.Items[0]["id"] != "log_c" || page.Items[1]["id"] != "log_b" || page.NextCursor == "" {
		t.Fatalf("page1 = %v cursor=%q", page.Items, page.NextCursor)
	}
	page2, err := d.QueryLogs(ctx, store.LogQuery{From: from, To: to, Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatalf("QueryLogs page2: %v", err)
	}
	if len(page2.Items) != 1 || page2.Items[0]["id"] != "log_a" || page2.NextCursor != "" {
		t.Fatalf("page2 = %v cursor=%q", page2.Items, page2.NextCursor)
	}
	errorsOnly, err := d.QueryLogs(ctx, store.LogQuery{From: from, To: to, Level: "error", Limit: 10})
	if err != nil {
		t.Fatalf("QueryLogs level: %v", err)
	}
	if len(errorsOnly.Items) != 1 || errorsOnly.Items[0]["id"] != "log_b" {
		t.Fatalf("error logs = %v", errorsOnly.Items)
	}
	if _, err := d.QueryLogs(ctx, store.LogQuery{From: from, To: to, Limit: 1, Cursor: "bad-cursor"}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("invalid cursor err = %v, want ErrInvalidCursor", err)
	}

	raw := testdynamo.RawClient(t)
	ttl, err := raw.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{TableName: aws.String(d.TableName())})
	if err != nil {
		t.Fatalf("DescribeTimeToLive: %v", err)
	}
	if ttl.TimeToLiveDescription == nil || ttl.TimeToLiveDescription.TimeToLiveStatus != types.TimeToLiveStatusEnabled ||
		aws.ToString(ttl.TimeToLiveDescription.AttributeName) != "expiresAt" {
		t.Fatalf("table TTL = %+v", ttl.TimeToLiveDescription)
	}
	scan, err := raw.Scan(ctx, &dynamodb.ScanInput{
		TableName:                aws.String(d.TableName()),
		FilterExpression:         aws.String("begins_with(#pk, :p)"),
		ExpressionAttributeNames: map[string]string{"#pk": "pk"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":p": &types.AttributeValueMemberS{Value: "log#"},
		},
	})
	if err != nil {
		t.Fatalf("Scan logs: %v", err)
	}
	if len(scan.Items) != 3 {
		t.Fatalf("log item count = %d, want 3", len(scan.Items))
	}
	for _, item := range scan.Items {
		if _, ok := item["expiresAt"]; !ok {
			t.Fatalf("log item missing expiresAt: %v", item)
		}
		if _, ok := item["data"].(*types.AttributeValueMemberM); !ok {
			t.Fatalf("log item missing data map: %v", item)
		}
	}
}

func TestLogsQueryBudgetReturnsContinuationCursor(t *testing.T) {
	d := newAuthTokenStore(t)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 20, 23, 59, 59, 0, time.UTC)
	page, err := d.QueryLogs(context.Background(), store.LogQuery{From: from, To: to, Limit: 10})
	if err != nil {
		t.Fatalf("QueryLogs across many empty days: %v", err)
	}
	if page.NextCursor == "" {
		t.Fatalf("expected bounded partial-page cursor, got %+v", page)
	}
}

func TestBackupStatusReturnsMetadataShape(t *testing.T) {
	d := newAuthTokenStore(t)
	status, err := d.GetBackupStatus(context.Background())
	if err != nil {
		t.Fatalf("GetBackupStatus: %v", err)
	}
	if status.Table != d.TableName() || status.Backups == nil || status.RestoreGuidance == "" {
		t.Fatalf("backup status = %+v", status)
	}
	if !status.Supported && status.Message == "" {
		t.Fatalf("unsupported backup status has no message: %+v", status)
	}
}
