package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const maxTransactItems = 100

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

func (d *Dynamo) recordItem(collectionID string, rec map[string]any) (map[string]types.AttributeValue, error) {
	id := fmt.Sprint(rec["id"])
	created := fmt.Sprint(rec["created"])
	dataAV, err := toAttr(rec)
	if err != nil {
		return nil, err
	}
	return map[string]types.AttributeValue{
		"pk":     sAttr(recordPK(collectionID, id)),
		"sk":     sAttr(recordSK),
		"data":   dataAV,
		"gsi1pk": sAttr(recordsGSIPK(collectionID)),
		"gsi1sk": sAttr(created + "#" + id),
	}, nil
}

// CreateRecord stores a new record and its index entries atomically. It fails
// with ErrConflict if the id already exists.
func (d *Dynamo) CreateRecord(ctx context.Context, collectionID string, rec map[string]any, indexFields []string) error {
	entry, err := d.recordItem(collectionID, rec)
	if err != nil {
		return err
	}
	entries, err := d.buildIndexEntries(collectionID, rec, indexFields)
	if err != nil {
		return err
	}

	items := make([]types.TransactWriteItem, 0, 1+len(entries))
	items = append(items, types.TransactWriteItem{
		Put: &types.Put{
			TableName:           aws.String(d.table),
			Item:                entry,
			ConditionExpression: aws.String("attribute_not_exists(pk)"),
		},
	})
	for _, e := range entries {
		items = append(items, types.TransactWriteItem{
			Put: &types.Put{TableName: aws.String(d.table), Item: e.item},
		})
	}
	if len(items) > maxTransactItems {
		return fmt.Errorf("record %s needs %d write actions, limit is %d", rec["id"], len(items), maxTransactItems)
	}

	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	if err != nil {
		if isConditionalFailure(err, 0) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// PutRecord overwrites an existing record and reconciles its index entries
// (deleting entries for old values and adding entries for new ones) in a
// single transaction. oldRec is the record read before the update.
func (d *Dynamo) PutRecord(ctx context.Context, collectionID string, oldRec, rec map[string]any, indexFields []string) error {
	entry, err := d.recordItem(collectionID, rec)
	if err != nil {
		return err
	}
	newEntries, err := d.buildIndexEntries(collectionID, rec, indexFields)
	if err != nil {
		return err
	}
	var oldEntries []indexEntry
	if oldRec != nil {
		oldEntries, err = d.buildIndexEntries(collectionID, oldRec, indexFields)
		if err != nil {
			return err
		}
	}
	oldByKey := indexEntriesByKey(oldEntries)
	newByKey := indexEntriesByKey(newEntries)

	items := make([]types.TransactWriteItem, 0, 1+len(oldEntries)+len(newEntries))
	items = append(items, types.TransactWriteItem{
		Put: &types.Put{
			TableName:           aws.String(d.table),
			Item:                entry,
			ConditionExpression: aws.String("attribute_exists(pk)"),
		},
	})
	for key, e := range oldByKey {
		if _, keep := newByKey[key]; keep {
			continue
		}
		items = append(items, types.TransactWriteItem{
			Delete: &types.Delete{
				TableName: aws.String(d.table),
				Key: map[string]types.AttributeValue{
					"pk": sAttr(e.pk),
					"sk": sAttr(e.sk),
				},
			},
		})
	}
	for key, e := range newByKey {
		if _, exists := oldByKey[key]; exists {
			continue
		}
		items = append(items, types.TransactWriteItem{
			Put: &types.Put{TableName: aws.String(d.table), Item: e.item},
		})
	}
	if len(items) > maxTransactItems {
		return fmt.Errorf("record %s update needs %d write actions, limit is %d", rec["id"], len(items), maxTransactItems)
	}

	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	if err != nil {
		if isConditionalFailure(err, 0) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// DeleteRecord removes a record and its index entries atomically.
func (d *Dynamo) DeleteRecord(ctx context.Context, collectionID, recordID string, oldRec map[string]any, indexFields []string) error {
	items := []types.TransactWriteItem{
		{
			Delete: &types.Delete{
				TableName: aws.String(d.table),
				Key: map[string]types.AttributeValue{
					"pk": sAttr(recordPK(collectionID, recordID)),
					"sk": sAttr(recordSK),
				},
			},
		},
	}
	if oldRec != nil {
		entries, err := d.buildIndexEntries(collectionID, oldRec, indexFields)
		if err != nil {
			return err
		}
		for _, e := range entries {
			items = append(items, types.TransactWriteItem{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key: map[string]types.AttributeValue{
						"pk": sAttr(e.pk),
						"sk": sAttr(e.sk),
					},
				},
			})
		}
	}
	if len(items) > maxTransactItems {
		return fmt.Errorf("record %s delete needs %d write actions, limit is %d", recordID, len(items), maxTransactItems)
	}
	_, err := d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	return err
}

func isConditionalFailure(err error, index int) bool {
	var canceled *types.TransactionCanceledException
	if !errors.As(err, &canceled) {
		return false
	}
	if index >= len(canceled.CancellationReasons) {
		return false
	}
	reason := canceled.CancellationReasons[index]
	return reason.Code != nil && *reason.Code == "ConditionalCheckFailed"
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

// DeleteRecords deletes every record of a collection together with its index
// entries. It scans the base table with strong consistency so recently written
// index entries are not missed.
func (d *Dynamo) DeleteRecords(ctx context.Context, collectionID string) error {
	prefixes := append([]string{recordScopePrefix(collectionID)}, indexScopePrefixes(collectionID)...)
	return d.deleteByScanPrefixes(ctx, prefixes)
}
