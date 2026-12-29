package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

var errTooManyUnprocessed = errors.New("too many unprocessed DynamoDB items")

// scanPrefixes scans the base table with strong consistency (optional) and
// calls fn for every item whose pk begins with any of prefixes.
func (d *Dynamo) scanPrefixes(ctx context.Context, prefixes []string, consistent bool, fn func(item map[string]types.AttributeValue) error) error {
	if len(prefixes) == 0 {
		return nil
	}
	names := map[string]string{"#pk": "pk"}
	values := make(map[string]types.AttributeValue, len(prefixes))
	conds := make([]string, 0, len(prefixes))
	for i, prefix := range prefixes {
		ph := fmt.Sprintf(":p%d", i)
		conds = append(conds, "begins_with(#pk, "+ph+")")
		values[ph] = sAttr(prefix)
	}

	var startKey map[string]types.AttributeValue
	for {
		out, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:                 aws.String(d.table),
			ConsistentRead:            aws.Bool(consistent),
			FilterExpression:          aws.String(strings.Join(conds, " OR ")),
			ExpressionAttributeNames:  names,
			ExpressionAttributeValues: values,
			ExclusiveStartKey:         startKey,
		})
		if err != nil {
			return err
		}
		for _, item := range out.Items {
			if err := fn(item); err != nil {
				return err
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			return nil
		}
		startKey = out.LastEvaluatedKey
	}
}

func (d *Dynamo) scanRecords(ctx context.Context, collectionID string, fn func(rec map[string]any) error) (int, error) {
	return d.scanRecordsWithRev(ctx, collectionID, func(rec map[string]any, _ string) error {
		return fn(rec)
	})
}

func (d *Dynamo) scanRecordsWithRev(ctx context.Context, collectionID string, fn func(rec map[string]any, rev string) error) (int, error) {
	count := 0
	err := d.scanPrefixes(ctx, []string{recordScopePrefix(collectionID)}, true, func(item map[string]types.AttributeValue) error {
		rec, err := decodeData(item, "data")
		if err != nil {
			return err
		}
		if err := fn(rec, attrString(item, "rev")); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

func (d *Dynamo) getRecordWithRev(ctx context.Context, collectionID, recordID string) (map[string]any, string, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(recordPK(collectionID, recordID)),
			"sk": sAttr(recordSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, "", err
	}
	if len(out.Item) == 0 {
		return nil, "", ErrNotFound
	}
	rec, err := decodeData(out.Item, "data")
	if err != nil {
		return nil, "", err
	}
	return rec, attrString(out.Item, "rev"), nil
}

func (d *Dynamo) deleteByScanPrefixes(ctx context.Context, prefixes []string) error {
	var keys []map[string]types.AttributeValue
	flush := func() error {
		if len(keys) == 0 {
			return nil
		}
		err := d.batchDeleteKeys(ctx, keys)
		keys = keys[:0]
		return err
	}
	err := d.scanPrefixes(ctx, prefixes, true, func(item map[string]types.AttributeValue) error {
		pk := attrString(item, "pk")
		sk := attrString(item, "sk")
		if pk == "" || sk == "" {
			return fmt.Errorf("scanned item is missing primary key attributes")
		}
		keys = append(keys, map[string]types.AttributeValue{"pk": sAttr(pk), "sk": sAttr(sk)})
		if len(keys) >= 25 {
			return flush()
		}
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}

func (d *Dynamo) batchDeleteKeys(ctx context.Context, keys []map[string]types.AttributeValue) error {
	for start := 0; start < len(keys); start += 25 {
		end := min(start+25, len(keys))
		requests := make([]types.WriteRequest, 0, end-start)
		for _, key := range keys[start:end] {
			requests = append(requests, types.WriteRequest{
				DeleteRequest: &types.DeleteRequest{Key: key},
			})
		}
		pending := map[string][]types.WriteRequest{d.table: requests}
		for attempt := 0; len(pending[d.table]) > 0; attempt++ {
			if attempt > 8 {
				return errTooManyUnprocessed
			}
			out, err := d.client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
			if err != nil {
				return err
			}
			pending = out.UnprocessedItems
			if len(pending[d.table]) > 0 {
				time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
			}
		}
	}
	return nil
}

func (d *Dynamo) batchPutItems(ctx context.Context, items []map[string]types.AttributeValue) error {
	for start := 0; start < len(items); start += 25 {
		end := min(start+25, len(items))
		requests := make([]types.WriteRequest, 0, end-start)
		for _, item := range items[start:end] {
			requests = append(requests, types.WriteRequest{
				PutRequest: &types.PutRequest{Item: item},
			})
		}
		pending := map[string][]types.WriteRequest{d.table: requests}
		for attempt := 0; len(pending[d.table]) > 0; attempt++ {
			if attempt > 8 {
				return errTooManyUnprocessed
			}
			out, err := d.client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{RequestItems: pending})
			if err != nil {
				return err
			}
			pending = out.UnprocessedItems
			if len(pending[d.table]) > 0 {
				time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
			}
		}
	}
	return nil
}
