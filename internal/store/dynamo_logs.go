package store

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	logDateLayout     = "2006-01-02"
	logShardCount     = 8
	maxLogQueryCalls  = 64
	logTimestampWidth = 20
)

var logLevels = []string{"debug", "info", "warn", "error"}

type logCursor struct {
	Day string `json:"day"`
	SK  string `json:"sk,omitempty"`
}

type logCandidate struct {
	sk    string
	entry map[string]any
}

func logShard(id string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	return int(h.Sum32() % logShardCount)
}

func logPartition(created time.Time, level, id string) string {
	return fmt.Sprintf("log#%s#%s#%d", created.UTC().Format(logDateLayout), level, logShard(id))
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
		"pk":        sAttr(logPartition(created, level, id)),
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

// QueryLogs reads descending pages across sharded level partitions with
// bounded DynamoDB work. When the scan budget is reached a partial page and a
// valid continuation cursor are returned.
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
	levels := logLevels
	if q.Level != "" {
		levels = []string{q.Level}
	}
	items := make([]map[string]any, 0, q.Limit)
	queriesUsed := 0
	names := map[string]string{"#pk": "pk", "#sk": "sk"}

	for i := startIndex; i < len(days); i++ {
		day := days[i]
		dayStart, _ := time.Parse(time.RFC3339, day+"T00:00:00Z")
		dayEnd := dayStart.Add(24 * time.Hour)
		loTime := maxTime(q.From, dayStart)
		hiTime := minTime(q.To, dayEnd.Add(-time.Nanosecond))
		if hiTime.Before(loTime) {
			continue
		}
		streamQueries := len(levels) * logShardCount
		if queriesUsed+streamQueries > maxLogQueryCalls {
			return LogPage{Items: items, NextCursor: encodeLogCursor(day, "")}, nil
		}
		limitPerStream := q.Limit
		upper := fmt.Sprintf("%0*d#", logTimestampWidth, hiTime.UTC().UnixNano()+1)
		cursorActive := i == startIndex && cursor != nil && cursor.SK != ""
		if cursorActive {
			upper = cursor.SK
			limitPerStream++
		}
		candidates := make([]logCandidate, 0, streamQueries*limitPerStream)
		for _, level := range levels {
			for shard := range logShardCount {
				pk := fmt.Sprintf("log#%s#%s#%d", day, level, shard)
				values := map[string]types.AttributeValue{
					":pk": sAttr(pk),
					":lo": sAttr(fmt.Sprintf("%0*d#", logTimestampWidth, loTime.UTC().UnixNano())),
					":hi": sAttr(upper),
				}
				out, err := d.client.Query(ctx, &dynamodb.QueryInput{
					TableName:                 aws.String(d.table),
					KeyConditionExpression:    aws.String("#pk = :pk AND #sk BETWEEN :lo AND :hi"),
					ExpressionAttributeNames:  names,
					ExpressionAttributeValues: values,
					ScanIndexForward:          aws.Bool(false),
					Limit:                     aws.Int32(int32(limitPerStream)),
				})
				queriesUsed++
				if err != nil {
					return LogPage{}, err
				}
				for _, item := range out.Items {
					sk := attrString(item, "sk")
					if cursorActive && sk == cursor.SK {
						continue
					}
					entry, err := decodeData(item, "data")
					if err != nil {
						return LogPage{}, err
					}
					candidates = append(candidates, logCandidate{sk: sk, entry: entry})
				}
			}
		}
		sort.Slice(candidates, func(a, b int) bool {
			return candidates[a].sk > candidates[b].sk
		})
		lastSK := ""
		for _, candidate := range candidates {
			if len(items) >= q.Limit {
				break
			}
			items = append(items, candidate.entry)
			lastSK = candidate.sk
		}
		if len(items) >= q.Limit {
			return LogPage{Items: items, NextCursor: encodeLogCursor(day, lastSK)}, nil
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
