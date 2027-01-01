package store

import (
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// recordWriteActions returns the actions of one write, primary record action
// first, followed by its index entry changes.
func (d *Dynamo) recordWriteActions(w RecordWrite) ([]types.TransactWriteItem, error) {
	switch w.Op {
	case RecordCreate:
		return d.createActions(w)
	case RecordPut:
		return d.putActions(w)
	case RecordDelete:
		return d.deleteActions(w)
	}
	return nil, fmt.Errorf("unknown record write op %d", w.Op)
}

func (d *Dynamo) createActions(w RecordWrite) ([]types.TransactWriteItem, error) {
	entry, err := d.recordItem(w.CollectionID, w.New)
	if err != nil {
		return nil, err
	}
	entries, err := d.buildIndexEntries(w.CollectionID, w.Index.Generation, w.New, w.Index.Fields)
	if err != nil {
		return nil, err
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
		items = append(items, d.indexPut(e))
	}
	return items, nil
}

func (d *Dynamo) putActions(w RecordWrite) ([]types.TransactWriteItem, error) {
	entry, err := d.recordItem(w.CollectionID, w.New)
	if err != nil {
		return nil, err
	}
	newEntries, err := d.buildIndexEntries(w.CollectionID, w.Index.Generation, w.New, w.Index.Fields)
	if err != nil {
		return nil, err
	}
	var oldEntries []indexEntry
	if w.Old != nil {
		oldEntries, err = d.buildIndexEntries(w.CollectionID, w.Index.Generation, w.Old, w.Index.Fields)
		if err != nil {
			return nil, err
		}
	}
	oldByKey := indexEntriesByKey(oldEntries)
	newByKey := indexEntriesByKey(newEntries)

	put := &types.Put{
		TableName:           aws.String(d.table),
		Item:                entry,
		ConditionExpression: aws.String("attribute_exists(pk)"),
	}
	if w.ExpectedRev != "" {
		put.ConditionExpression = aws.String("attribute_exists(pk) AND #rev = :rev")
		put.ExpressionAttributeNames = map[string]string{"#rev": "rev"}
		put.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": sAttr(w.ExpectedRev)}
	}
	items := make([]types.TransactWriteItem, 0, 1+len(oldEntries)+len(newEntries))
	items = append(items, types.TransactWriteItem{Put: put})
	for key, e := range oldByKey {
		if _, keep := newByKey[key]; !keep {
			items = append(items, d.indexDelete(e))
		}
	}
	for key, e := range newByKey {
		if _, exists := oldByKey[key]; !exists {
			items = append(items, d.indexPut(e))
		}
	}
	return items, nil
}

func (d *Dynamo) deleteActions(w RecordWrite) ([]types.TransactWriteItem, error) {
	del := &types.Delete{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(recordPK(w.CollectionID, w.RecordID)),
			"sk": sAttr(recordSK),
		},
	}
	if w.ExpectedRev != "" {
		del.ConditionExpression = aws.String("attribute_exists(pk) AND #rev = :rev")
		del.ExpressionAttributeNames = map[string]string{"#rev": "rev"}
		del.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": sAttr(w.ExpectedRev)}
	}
	items := []types.TransactWriteItem{{Delete: del}}
	if w.Old == nil {
		return items, nil
	}
	entries, err := d.buildIndexEntries(w.CollectionID, w.Index.Generation, w.Old, w.Index.Fields)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		items = append(items, d.indexDelete(e))
	}
	return items, nil
}

func (d *Dynamo) indexPut(e indexEntry) types.TransactWriteItem {
	return types.TransactWriteItem{
		Put: &types.Put{TableName: aws.String(d.table), Item: e.item},
	}
}

func (d *Dynamo) indexDelete(e indexEntry) types.TransactWriteItem {
	return types.TransactWriteItem{
		Delete: &types.Delete{
			TableName: aws.String(d.table),
			Key: map[string]types.AttributeValue{
				"pk": sAttr(e.pk),
				"sk": sAttr(e.sk),
			},
		},
	}
}
