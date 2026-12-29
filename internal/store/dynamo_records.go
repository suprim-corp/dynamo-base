package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const maxTransactItems = 100

func (d *Dynamo) indexStateGuard(collectionID string, index RecordIndex) (types.TransactWriteItem, bool) {
	if index.ActiveGen == "" {
		return types.TransactWriteItem{}, false
	}
	condition := "attribute_exists(pk) AND attribute_not_exists(#data.#build) AND #data.#gen = :active"
	values := map[string]types.AttributeValue{":active": sAttr(index.ActiveGen)}
	if index.BuildGen != "" {
		condition = "attribute_exists(pk) AND #data.#build = :build AND #data.#gen = :active"
		values[":build"] = sAttr(index.BuildGen)
	}
	return types.TransactWriteItem{
		ConditionCheck: &types.ConditionCheck{
			TableName:           aws.String(d.table),
			Key:                 map[string]types.AttributeValue{"pk": sAttr(collectionPK(collectionID)), "sk": sAttr(metaSK)},
			ConditionExpression: aws.String(condition),
			ExpressionAttributeNames: map[string]string{
				"#data":  "data",
				"#gen":   "indexGen",
				"#build": "indexBuildGen",
			},
			ExpressionAttributeValues: values,
		},
	}, true
}

func newRecordRev() (string, error) {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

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

// GetRecords fetches records by id in batch chunks, strongly consistent.
func (d *Dynamo) GetRecords(ctx context.Context, collectionID string, ids []string) (map[string]map[string]any, error) {
	out := make(map[string]map[string]any, len(ids))
	seen := make(map[string]bool, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	for start := 0; start < len(unique); start += 100 {
		end := start + 100
		if end > len(unique) {
			end = len(unique)
		}
		keys := make([]map[string]types.AttributeValue, 0, end-start)
		for _, id := range unique[start:end] {
			keys = append(keys, map[string]types.AttributeValue{
				"pk": sAttr(recordPK(collectionID, id)),
				"sk": sAttr(recordSK),
			})
		}
		res, err := d.client.BatchGetItem(ctx, &dynamodb.BatchGetItemInput{
			RequestItems: map[string]types.KeysAndAttributes{
				d.table: {
					Keys:           keys,
					ConsistentRead: aws.Bool(true),
				},
			},
		})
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
	}
	return out, nil
}

func (d *Dynamo) recordItem(collectionID string, rec map[string]any) (map[string]types.AttributeValue, error) {
	id := fmt.Sprint(rec["id"])
	created := fmt.Sprint(rec["created"])
	dataAV, err := toAttr(rec)
	if err != nil {
		return nil, err
	}
	rev, err := newRecordRev()
	if err != nil {
		return nil, err
	}
	return map[string]types.AttributeValue{
		"pk":     sAttr(recordPK(collectionID, id)),
		"sk":     sAttr(recordSK),
		"data":   dataAV,
		"rev":    sAttr(rev),
		"gsi1pk": sAttr(recordsGSIPK(collectionID)),
		"gsi1sk": sAttr(created + "#" + id),
	}, nil
}

// CreateRecord stores a new record and its index entries atomically. It fails
// with ErrConflict if the id already exists.
func (d *Dynamo) CreateRecord(ctx context.Context, collectionID string, rec map[string]any, index RecordIndex) error {
	entry, err := d.recordItem(collectionID, rec)
	if err != nil {
		return err
	}
	entries, err := d.buildIndexEntries(collectionID, index.Generation, rec, index.Fields)
	if err != nil {
		return err
	}

	guard, hasGuard := d.indexStateGuard(collectionID, index)
	items := make([]types.TransactWriteItem, 0, 2+len(entries))
	if hasGuard {
		items = append(items, guard)
	}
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
		if hasGuard && isConditionalFailure(err, 0) {
			return ErrIndexStateChanged
		}
		putIdx := 0
		if hasGuard {
			putIdx = 1
		}
		if isConditionalFailure(err, putIdx) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// PutRecord overwrites an existing record and reconciles its index entries
// (deleting entries for old values and adding entries for new ones) in a
// single transaction. oldRec is the record read before the update.
func (d *Dynamo) PutRecord(ctx context.Context, collectionID string, oldRec, rec map[string]any, index RecordIndex) error {
	entry, err := d.recordItem(collectionID, rec)
	if err != nil {
		return err
	}
	newEntries, err := d.buildIndexEntries(collectionID, index.Generation, rec, index.Fields)
	if err != nil {
		return err
	}
	var oldEntries []indexEntry
	if oldRec != nil {
		oldEntries, err = d.buildIndexEntries(collectionID, index.Generation, oldRec, index.Fields)
		if err != nil {
			return err
		}
	}
	oldByKey := indexEntriesByKey(oldEntries)
	newByKey := indexEntriesByKey(newEntries)

	guard, hasGuard := d.indexStateGuard(collectionID, index)
	items := make([]types.TransactWriteItem, 0, 2+len(oldEntries)+len(newEntries))
	if hasGuard {
		items = append(items, guard)
	}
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
		if hasGuard && isConditionalFailure(err, 0) {
			return ErrIndexStateChanged
		}
		putIdx := 0
		if hasGuard {
			putIdx = 1
		}
		if isConditionalFailure(err, putIdx) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// DeleteRecord removes a record and its index entries atomically.
func (d *Dynamo) DeleteRecord(ctx context.Context, collectionID, recordID string, oldRec map[string]any, index RecordIndex) error {
	items := make([]types.TransactWriteItem, 0, 2)
	if guard, ok := d.indexStateGuard(collectionID, index); ok {
		items = append(items, guard)
	}
	items = append(items, types.TransactWriteItem{
		Delete: &types.Delete{
			TableName: aws.String(d.table),
			Key: map[string]types.AttributeValue{
				"pk": sAttr(recordPK(collectionID, recordID)),
				"sk": sAttr(recordSK),
			},
		},
	})
	if oldRec != nil {
		entries, err := d.buildIndexEntries(collectionID, index.Generation, oldRec, index.Fields)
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
	if err != nil && index.ActiveGen != "" && isConditionalFailure(err, 0) {
		return ErrIndexStateChanged
	}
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
