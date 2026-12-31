package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const logDateLayout = "2006-01-02"

type logCursor struct {
	Day string `json:"day"`
	SK  string `json:"sk,omitempty"`
}

func logPartition(created time.Time) string {
	return "log#" + created.UTC().Format(logDateLayout)
}

func logSortKey(created time.Time, id string) string {
	return fmt.Sprintf("%020d#%s", created.UTC().UnixNano(), id)
}

func (d *Dynamo) logItem(entry map[string]any, created, expires time.Time) (map[string]types.AttributeValue, error) {
	id, _ := entry["id"].(string)
	level, _ := entry["level"].(string)
	if id == "" || level == "" {
		return nil, errors.New("log entry requires id and level")
	}
	data, err := toAttr(entry)
	if err != nil {
		return nil, err
	}
	return map[string]types.AttributeValue{
		"pk":        sAttr(logPartition(created)),
		"sk":        sAttr(logSortKey(created, id)),
		"level":     sAttr(level),
		"expiresAt": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expires.UTC().Unix())},
		"data":      data,
	}, nil
}

// PutLog stores one structured log entry with an expiresAt TTL attribute.
func (d *Dynamo) PutLog(ctx context.Context, entry map[string]any, created, expires time.Time) error {
	item, err := d.logItem(entry, created, expires)
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	})
	return err
}

// QueryLogs reads descending log pages across date partitions. The cursor is
// opaque to callers and resumes after the last returned item.
func (d *Dynamo) QueryLogs(ctx context.Context, q LogQuery) (LogPage, error) {
	if q.From.IsZero() || q.To.IsZero() || q.To.Before(q.From) {
		return LogPage{}, errors.New("invalid log query time range")
	}
	if q.Limit <= 0 {
		return LogPage{}, errors.New("log query limit must be positive")
	}
	var cursor *logCursor
	if q.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err != nil {
			return LogPage{}, ErrInvalidCursor
		}
		var parsed logCursor
		if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Day == "" {
			return LogPage{}, ErrInvalidCursor
		}
		cursor = &parsed
	}
	days := logDays(q.From, q.To)
	startIndex := 0
	if cursor != nil {
		found := false
		for i, day := range days {
			if day == cursor.Day {
				startIndex = i
				found = true
				break
			}
		}
		if !found {
			return LogPage{}, ErrInvalidCursor
		}
	}
	items := make([]map[string]any, 0, q.Limit)
	names := map[string]string{
		"#pk": "pk",
		"#sk": "sk",
	}
	for i := startIndex; i < len(days); i++ {
		day := days[i]
		dayStart, _ := time.Parse(time.RFC3339, day+"T00:00:00Z")
		dayEnd := dayStart.Add(24 * time.Hour)
		if q.To.Add(time.Nanosecond).Before(dayStart) || q.From.After(dayEnd) {
			continue
		}
		lo := maxTime(q.From, dayStart)
		hi := minTime(q.To, dayEnd.Add(-time.Nanosecond))
		if hi.Before(lo) {
			continue
		}
		values := map[string]types.AttributeValue{
			":pk": sAttr(logPartition(dayStart)),
			":lo": sAttr(fmt.Sprintf("%020d#", lo.UTC().UnixNano())),
			":hi": sAttr(fmt.Sprintf("%020d#\xff", hi.UTC().UnixNano())),
		}
		keyExpr := "#pk = :pk AND #sk BETWEEN :lo AND :hi"
		filterExpr := ""
		queryNames := names
		if q.Level != "" {
			queryNames = map[string]string{"#pk": "pk", "#sk": "sk", "#level": "level"}
			filterExpr = "#level = :level"
			values[":level"] = sAttr(q.Level)
		}
		var startKey map[string]types.AttributeValue
		if i == startIndex && cursor != nil && cursor.SK != "" {
			startKey = map[string]types.AttributeValue{
				"pk": sAttr(logPartition(dayStart)),
				"sk": sAttr(cursor.SK),
			}
		}
		for {
			remaining := q.Limit - len(items)
			if remaining <= 0 {
				return LogPage{Items: items, NextCursor: encodeLogCursor(day, lastLogSK(items, dayStart))}, nil
			}
			out, err := d.client.Query(ctx, &dynamodb.QueryInput{
				TableName:                 aws.String(d.table),
				KeyConditionExpression:    aws.String(keyExpr),
				FilterExpression:          optionalString(filterExpr),
				ExpressionAttributeNames:  queryNames,
				ExpressionAttributeValues: values,
				ScanIndexForward:          aws.Bool(false),
				Limit:                     aws.Int32(int32(remaining)),
				ExclusiveStartKey:         startKey,
			})
			if err != nil {
				return LogPage{}, err
			}
			for _, item := range out.Items {
				entry, err := decodeData(item, "data")
				if err != nil {
					return LogPage{}, err
				}
				items = append(items, entry)
			}
			if len(items) >= q.Limit {
				return LogPage{Items: items, NextCursor: encodeLogCursor(day, lastLogSK(items, dayStart))}, nil
			}
			if len(out.LastEvaluatedKey) == 0 {
				break
			}
			startKey = out.LastEvaluatedKey
		}
	}
	return LogPage{Items: items}, nil
}

func logDays(from, to time.Time) []string {
	start := from.UTC().Truncate(24 * time.Hour)
	end := to.UTC().Truncate(24 * time.Hour)
	if end.Before(start) {
		return nil
	}
	count := int(end.Sub(start)/(24*time.Hour)) + 1
	if count > 366 {
		count = 366
	}
	days := make([]string, 0, count)
	for day := end; !day.Before(start); day = day.Add(-24 * time.Hour) {
		days = append(days, day.Format(logDateLayout))
		if len(days) == count {
			break
		}
	}
	return days
}

func encodeLogCursor(day, sk string) string {
	raw, _ := json.Marshal(logCursor{Day: day, SK: sk})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func lastLogSK(items []map[string]any, dayStart time.Time) string {
	if len(items) == 0 {
		return ""
	}
	last := items[len(items)-1]
	id, _ := last["id"].(string)
	created := dayStart
	if raw, ok := last["created"].(string); ok {
		if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			created = parsed.UTC()
		}
	}
	return logSortKey(created, id)
}

func optionalString(v string) *string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return aws.String(v)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
