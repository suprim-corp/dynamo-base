package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// GetRecord fetches a record by collection id and record id.
func (d *Dynamo) GetRecord(ctx context.Context, collectionID, recordID string) (map[string]any, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(recordPK(collectionID, recordID)),
			"sk": sAttr(recordSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	if len(out.Item) == 0 {
		return nil, ErrNotFound
	}
	return decodeData(out.Item, "data")
}

// CreateRecord stores a new record, failing with ErrConflict if the id exists.
func (d *Dynamo) CreateRecord(ctx context.Context, collectionID string, rec map[string]any) error {
	err := d.putRecordItem(ctx, collectionID, rec, "attribute_not_exists(pk)")
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ErrConflict
		}
	}
	return err
}

// PutRecord overwrites an existing record.
func (d *Dynamo) PutRecord(ctx context.Context, collectionID string, rec map[string]any) error {
	return d.putRecordItem(ctx, collectionID, rec, "")
}

func (d *Dynamo) putRecordItem(ctx context.Context, collectionID string, rec map[string]any, condition string) error {
	id := fmt.Sprint(rec["id"])
	created := fmt.Sprint(rec["created"])
	dataAV, err := toAttr(rec)
	if err != nil {
		return err
	}

	input := &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item: map[string]types.AttributeValue{
			"pk":     sAttr(recordPK(collectionID, id)),
			"sk":     sAttr(recordSK),
			"data":   dataAV,
			"gsi1pk": sAttr(recordsGSIPK(collectionID)),
			"gsi1sk": sAttr(created + "#" + id),
		},
	}
	if condition != "" {
		input.ConditionExpression = aws.String(condition)
	}

	_, err = d.client.PutItem(ctx, input)
	return err
}

// DeleteRecord removes a single record.
func (d *Dynamo) DeleteRecord(ctx context.Context, collectionID, recordID string) error {
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(recordPK(collectionID, recordID)),
			"sk": sAttr(recordSK),
		},
	})
	return err
}

// ListRecords returns all records of a collection ordered by the gsi1 sort key
// (created ascending, then id ascending). DynamoDB GSIs are eventually
// consistent; a read immediately after a write may briefly miss the change.
func (d *Dynamo) ListRecords(ctx context.Context, collectionID string) ([]map[string]any, error) {
	var out []map[string]any
	var startKey map[string]types.AttributeValue

	for {
		res, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			IndexName:              aws.String(tableGSIName),
			KeyConditionExpression: aws.String("#pk = :pk"),
			ExpressionAttributeNames: map[string]string{
				"#pk": "gsi1pk",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": sAttr(recordsGSIPK(collectionID)),
			},
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return nil, err
		}
		for _, item := range res.Items {
			rec, err := decodeData(item, "data")
			if err != nil {
				return nil, err
			}
			out = append(out, rec)
		}
		if len(res.LastEvaluatedKey) == 0 {
			break
		}
		startKey = res.LastEvaluatedKey
	}
	return out, nil
}

// DeleteRecords deletes every record of a collection.
func (d *Dynamo) DeleteRecords(ctx context.Context, collectionID string) error {
	type key struct {
		pk string
		sk string
	}

	var keys []key
	var startKey map[string]types.AttributeValue
	for {
		res, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			IndexName:              aws.String(tableGSIName),
			KeyConditionExpression: aws.String("#gpk = :pk"),
			ExpressionAttributeNames: map[string]string{
				"#gpk": "gsi1pk",
				"#bpk": "pk",
				"#sk":  "sk",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": sAttr(recordsGSIPK(collectionID)),
			},
			ProjectionExpression: aws.String("#bpk, #sk"),
			ExclusiveStartKey:    startKey,
		})
		if err != nil {
			return err
		}
		for _, item := range res.Items {
			pk, _ := fromAttr(item["pk"])
			sk, _ := fromAttr(item["sk"])
			keys = append(keys, key{pk: fmt.Sprint(pk), sk: fmt.Sprint(sk)})
		}
		if len(res.LastEvaluatedKey) == 0 {
			break
		}
		startKey = res.LastEvaluatedKey
	}

	const batchSize = 25
	for start := 0; start < len(keys); start += batchSize {
		end := min(start+batchSize, len(keys))
		requests := make([]types.WriteRequest, 0, end-start)
		for _, k := range keys[start:end] {
			requests = append(requests, types.WriteRequest{
				DeleteRequest: &types.DeleteRequest{
					Key: map[string]types.AttributeValue{
						"pk": sAttr(k.pk),
						"sk": sAttr(k.sk),
					},
				},
			})
		}

		pending := map[string][]types.WriteRequest{d.table: requests}
		for attempt := 0; len(pending[d.table]) > 0; attempt++ {
			if attempt > 8 {
				return fmt.Errorf("failed to delete %d records: unprocessed items remain", len(pending[d.table]))
			}
			res, err := d.client.BatchWriteItem(ctx, &dynamodb.BatchWriteItemInput{
				RequestItems: pending,
			})
			if err != nil {
				return err
			}
			pending = res.UnprocessedItems
			if len(pending[d.table]) > 0 {
				time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
			}
		}
	}
	return nil
}
