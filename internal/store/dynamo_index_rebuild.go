package store

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// ValidateIndexes reports whether every record of the collection can be
// represented in the given index fields, without modifying stored data.
func (d *Dynamo) ValidateIndexes(ctx context.Context, collectionID string, indexFields []string) error {
	if len(indexFields) == 0 {
		return nil
	}
	_, err := d.scanRecords(ctx, collectionID, func(rec map[string]any) error {
		_, err := d.buildIndexEntries(collectionID, rec, indexFields)
		if err != nil {
			return fmt.Errorf("record %v: %w", rec["id"], err)
		}
		return nil
	})
	return err
}

// RebuildIndexes deletes all existing index entries of a collection and
// recreates them for every record using indexFields. It returns the number of
// records indexed.
func (d *Dynamo) RebuildIndexes(ctx context.Context, collectionID string, indexFields []string) (int, error) {
	if err := d.deleteByScanPrefixes(ctx, indexScopePrefixes(collectionID)); err != nil {
		return 0, err
	}
	if len(indexFields) == 0 {
		return 0, nil
	}

	var pending []map[string]types.AttributeValue
	flush := func() error {
		if len(pending) == 0 {
			return nil
		}
		err := d.batchPutItems(ctx, pending)
		pending = pending[:0]
		return err
	}

	count, err := d.scanRecords(ctx, collectionID, func(rec map[string]any) error {
		entries, err := d.buildIndexEntries(collectionID, rec, indexFields)
		if err != nil {
			return fmt.Errorf("record %v: %w", rec["id"], err)
		}
		for _, e := range entries {
			pending = append(pending, e.item)
			if len(pending) >= 25 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return count, err
	}
	if err := flush(); err != nil {
		return count, err
	}
	return count, nil
}
