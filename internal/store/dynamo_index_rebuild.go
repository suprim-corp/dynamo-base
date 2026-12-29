package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const maxRebuildRetries = 5

var errRecordChanged = errors.New("record changed during index rebuild")

// ValidateIndexes reports whether every record of the collection can be
// encoded into the given index fields, without modifying stored data.
func (d *Dynamo) ValidateIndexes(ctx context.Context, collectionID string, fields []IndexField) error {
	if len(fields) == 0 {
		return nil
	}
	_, err := d.scanRecords(ctx, collectionID, func(rec map[string]any) error {
		if _, err := d.buildIndexEntries(collectionID, indexValidationGen, rec, fields); err != nil {
			return fmt.Errorf("record %v: %w", rec["id"], err)
		}
		return nil
	})
	return err
}

// RebuildIndexes populates a fresh index generation from every record of the
// collection. Entries are written one record per transaction conditioned on
// the record revision read, so concurrent record writes either win and
// invalidate the retry or reconcile their own entries in the same generation.
// The caller switches the collection to the returned generation after success.
func (d *Dynamo) RebuildIndexes(ctx context.Context, collectionID, generation string, fields []IndexField) (int, error) {
	if generation == "" {
		return 0, errors.New("index rebuild requires a generation")
	}
	if len(fields) == 0 {
		return 0, nil
	}

	count := 0
	_, err := d.scanRecordsWithRev(ctx, collectionID, func(rec map[string]any, rev string) error {
		rid := fmt.Sprint(rec["id"])
		currentRec, currentRev := rec, rev
		for attempt := 0; ; attempt++ {
			if attempt > maxRebuildRetries {
				return fmt.Errorf("index rebuild for record %s: %w", rid, errRecordChanged)
			}
			entries, err := d.buildIndexEntries(collectionID, generation, currentRec, fields)
			if err != nil {
				return fmt.Errorf("record %v: %w", rec["id"], err)
			}
			err = d.putRebuiltRecordEntries(ctx, collectionID, rid, currentRev, entries)
			if err == nil {
				count++
				return nil
			}
			if !errors.Is(err, errRecordChanged) {
				return err
			}
			currentRec, currentRev, err = d.getRecordWithRev(ctx, collectionID, rid)
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
		}
	})
	return count, err
}

func (d *Dynamo) putRebuiltRecordEntries(ctx context.Context, collectionID, recordID, rev string, entries []indexEntry) error {
	condition := "attribute_exists(pk) AND attribute_not_exists(#rev)"
	if rev != "" {
		condition = "attribute_exists(pk) AND #rev = :rev"
	}
	check := types.ConditionCheck{
		TableName:           aws.String(d.table),
		Key:                 map[string]types.AttributeValue{"pk": sAttr(recordPK(collectionID, recordID)), "sk": sAttr(recordSK)},
		ConditionExpression: aws.String(condition),
		ExpressionAttributeNames: map[string]string{
			"#rev": "rev",
		},
	}
	if rev != "" {
		check.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": sAttr(rev)}
	}
	items := make([]types.TransactWriteItem, 0, 1+len(entries))
	items = append(items, types.TransactWriteItem{ConditionCheck: &check})
	for _, e := range entries {
		items = append(items, types.TransactWriteItem{
			Put: &types.Put{TableName: aws.String(d.table), Item: e.item},
		})
	}
	if len(items) > maxTransactItems {
		return fmt.Errorf("record %s rebuild needs %d write actions, limit is %d", recordID, len(items), maxTransactItems)
	}
	_, err := d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	if err != nil {
		if isConditionalFailure(err, 0) {
			return errRecordChanged
		}
		return err
	}
	return nil
}

// DeleteIndexGenerationsExcept deletes index entries of all generations other
// than keepGeneration. Leftover entries of inactive generations are never
// queried, so failures here only affect storage, not correctness.
func (d *Dynamo) DeleteIndexGenerationsExcept(ctx context.Context, collectionID, keepGeneration string) error {
	keepPrefixes := []string{
		generationPrefix(collectionID, keepGeneration, "idxeq"),
		generationPrefix(collectionID, keepGeneration, "idxsort"),
		generationPrefix(collectionID, keepGeneration, "idxsortd"),
	}
	var keys []map[string]types.AttributeValue
	flush := func() error {
		if len(keys) == 0 {
			return nil
		}
		err := d.batchDeleteKeys(ctx, keys)
		keys = keys[:0]
		return err
	}
	err := d.scanPrefixes(ctx, indexScopePrefixes(collectionID), true, func(item map[string]types.AttributeValue) error {
		pk := attrString(item, "pk")
		sk := attrString(item, "sk")
		if pk == "" || sk == "" {
			return fmt.Errorf("scanned item is missing primary key attributes")
		}
		for _, prefix := range keepPrefixes {
			if strings.HasPrefix(pk, prefix) {
				return nil
			}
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
