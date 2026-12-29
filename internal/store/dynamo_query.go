package store

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const indexQueryBatchLimit = 100

// QueryRecords returns one batch of candidate records for a pushed-down query
// plan. Every candidate carries a cursor that resumes after that candidate, so
// the caller can stop mid-batch (for example when a page is full).
func (d *Dynamo) QueryRecords(ctx context.Context, q RecordQuery) (CandidateBatch, error) {
	switch q.Mode {
	case QueryEq, QueryRange:
		return d.queryIndexPartition(ctx, q)
	default:
		return d.queryAllRecords(ctx, q)
	}
}

func (d *Dynamo) queryAllRecords(ctx context.Context, q RecordQuery) (CandidateBatch, error) {
	allowed := map[string]bool{"pk": true, "sk": true, "gsi1pk": true, "gsi1sk": true}
	var startKey map[string]types.AttributeValue
	if q.Cursor != "" {
		decoded, err := decodeCursor(q.Cursor, allowed)
		if err != nil {
			return CandidateBatch{}, err
		}
		if len(decoded) != 4 || attrString(decoded, "gsi1pk") != recordsGSIPK(q.CollectionID) {
			return CandidateBatch{}, ErrInvalidCursor
		}
		startKey = decoded
	}

	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:              aws.String(d.table),
		IndexName:              aws.String(tableGSIName),
		KeyConditionExpression: aws.String("#gpk = :pk"),
		ExpressionAttributeNames: map[string]string{
			"#gpk": "gsi1pk",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":pk": sAttr(recordsGSIPK(q.CollectionID)),
		},
		ScanIndexForward:  aws.Bool(q.Ascending),
		Limit:             aws.Int32(indexQueryBatchLimit),
		ExclusiveStartKey: startKey,
	})
	if err != nil {
		return CandidateBatch{}, err
	}

	batch := CandidateBatch{Items: make([]QueryCandidate, 0, len(out.Items))}
	for _, item := range out.Items {
		rec, err := decodeData(item, "data")
		if err != nil {
			return CandidateBatch{}, err
		}
		key := map[string]types.AttributeValue{
			"pk":     item["pk"],
			"sk":     item["sk"],
			"gsi1pk": item["gsi1pk"],
			"gsi1sk": item["gsi1sk"],
		}
		cursor, err := encodeCursor(key)
		if err != nil {
			return CandidateBatch{}, err
		}
		batch.Items = append(batch.Items, QueryCandidate{Record: rec, Cursor: cursor})
	}
	batch.NextCursor, err = encodeCursor(out.LastEvaluatedKey)
	if err != nil {
		return CandidateBatch{}, err
	}
	return batch, nil
}

func (d *Dynamo) queryIndexPartition(ctx context.Context, q RecordQuery) (CandidateBatch, error) {
	pk, sortCond, names, values, empty, err := indexQueryCondition(q)
	if err != nil {
		return CandidateBatch{}, err
	}
	if empty {
		return CandidateBatch{Items: []QueryCandidate{}}, nil
	}

	allowed := map[string]bool{"pk": true, "sk": true}
	var startKey map[string]types.AttributeValue
	if q.Cursor != "" {
		decoded, err := decodeCursor(q.Cursor, allowed)
		if err != nil {
			return CandidateBatch{}, err
		}
		if len(decoded) != 2 || attrString(decoded, "pk") != pk {
			return CandidateBatch{}, ErrInvalidCursor
		}
		startKey = decoded
	}

	names["#pk"] = "pk"
	values[":pk"] = sAttr(pk)
	keyCond := "#pk = :pk"
	if sortCond != "" {
		keyCond += " AND " + sortCond
	}

	// Ascending queries use the ascending partition; descending queries use the
	// descending partition and scan it backwards. Both partitions store the
	// value encoding in ascending form, and the descending partition inverts
	// its tie suffix, so ties stay in created order in either direction.
	out, err := d.client.Query(ctx, &dynamodb.QueryInput{
		TableName:                 aws.String(d.table),
		KeyConditionExpression:    aws.String(keyCond),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
		ScanIndexForward:          aws.Bool(q.Ascending),
		Limit:                     aws.Int32(indexQueryBatchLimit),
		ExclusiveStartKey:         startKey,
		ConsistentRead:            aws.Bool(true),
	})
	if err != nil {
		return CandidateBatch{}, err
	}

	batch := CandidateBatch{Items: make([]QueryCandidate, 0, len(out.Items))}
	if len(out.Items) > 0 {
		rids := make([]string, 0, len(out.Items))
		seen := make(map[string]bool, len(out.Items))
		for _, item := range out.Items {
			rid := attrString(item, "rid")
			if rid == "" || seen[rid] {
				continue
			}
			seen[rid] = true
			rids = append(rids, rid)
		}
		records, err := d.getRecordsByIDs(ctx, q.CollectionID, rids)
		if err != nil {
			return CandidateBatch{}, err
		}
		for _, item := range out.Items {
			rec, ok := records[attrString(item, "rid")]
			if !ok {
				continue
			}
			key := map[string]types.AttributeValue{"pk": item["pk"], "sk": item["sk"]}
			cursor, err := encodeCursor(key)
			if err != nil {
				return CandidateBatch{}, err
			}
			batch.Items = append(batch.Items, QueryCandidate{Record: rec, Cursor: cursor})
		}
	}
	batch.NextCursor, err = encodeCursor(out.LastEvaluatedKey)
	if err != nil {
		return CandidateBatch{}, err
	}
	return batch, nil
}

// getRecordsByIDs batch-fetches records with strongly consistent reads.
func (d *Dynamo) getRecordsByIDs(ctx context.Context, collectionID string, ids []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(ids))
	for start := 0; start < len(ids); start += 100 {
		end := min(start+100, len(ids))
		chunk := ids[start:end]
		keys := make([]map[string]types.AttributeValue, 0, len(chunk))
		for _, id := range chunk {
			keys = append(keys, map[string]types.AttributeValue{
				"pk": sAttr(recordPK(collectionID, id)),
				"sk": sAttr(recordSK),
			})
		}
		pending := map[string]types.KeysAndAttributes{
			d.table: {Keys: keys, ConsistentRead: aws.Bool(true)},
		}
		for attempt := 0; len(pending) > 0; attempt++ {
			res, err := d.client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{RequestItems: pending})
			if err != nil {
				return nil, err
			}
			for _, item := range res.Responses[d.table] {
				rec, err := decodeData(item, "data")
				if err != nil {
					return nil, err
				}
				out[fmt.Sprint(rec["id"])] = rec
			}
			pending = res.UnprocessedKeys
			if len(pending) > 0 {
				if attempt >= 8 {
					return nil, errTooManyUnprocessed
				}
				time.Sleep(time.Duration(attempt+1) * 25 * time.Millisecond)
			}
		}
	}
	return out, nil
}
