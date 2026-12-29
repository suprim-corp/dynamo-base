package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// CreateCollection stores a new collection and its name lookup item atomically.
func (d *Dynamo) CreateCollection(ctx context.Context, col map[string]any) error {
	id := fmt.Sprint(col["id"])
	name := fmt.Sprint(col["name"])
	colAV, err := toAttr(col)
	if err != nil {
		return err
	}

	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{
				Put: &types.Put{
					TableName: aws.String(d.table),
					Item: map[string]types.AttributeValue{
						"pk":   sAttr(collectionPK(id)),
						"sk":   sAttr(metaSK),
						"data": colAV,
					},
					ConditionExpression: aws.String("attribute_not_exists(pk)"),
				},
			},
			{
				Put: &types.Put{
					TableName: aws.String(d.table),
					Item: map[string]types.AttributeValue{
						"pk": sAttr(collectionNamePK(name)),
						"sk": sAttr(metaSK),
						"id": sAttr(id),
					},
					ConditionExpression: aws.String("attribute_not_exists(pk)"),
				},
			},
		},
	})
	if err != nil {
		var canceled *types.TransactionCanceledException
		if errors.As(err, &canceled) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// GetCollection resolves a collection by id or name.
func (d *Dynamo) GetCollection(ctx context.Context, idOrName string) (map[string]any, error) {
	col, err := d.getCollectionByID(ctx, idOrName)
	if err == nil {
		return col, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(collectionNamePK(idOrName)),
			"sk": sAttr(metaSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	if len(out.Item) == 0 {
		return nil, ErrNotFound
	}
	v, err := fromAttr(out.Item["id"])
	if err != nil {
		return nil, err
	}
	id, ok := v.(string)
	if !ok || id == "" {
		return nil, ErrNotFound
	}
	return d.getCollectionByID(ctx, id)
}

func (d *Dynamo) getCollectionByID(ctx context.Context, id string) (map[string]any, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(collectionPK(id)),
			"sk": sAttr(metaSK),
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

// PutCollection updates an existing collection, renaming the name lookup item
// when the collection name changed.
func (d *Dynamo) PutCollection(ctx context.Context, col map[string]any, oldName string) error {
	id := fmt.Sprint(col["id"])
	name := fmt.Sprint(col["name"])
	colAV, err := toAttr(col)
	if err != nil {
		return err
	}

	items := []types.TransactWriteItem{
		{
			Put: &types.Put{
				TableName: aws.String(d.table),
				Item: map[string]types.AttributeValue{
					"pk":   sAttr(collectionPK(id)),
					"sk":   sAttr(metaSK),
					"data": colAV,
				},
				ConditionExpression: aws.String("attribute_exists(pk)"),
			},
		},
	}
	if oldName != "" && oldName != name {
		items = append(items,
			types.TransactWriteItem{
				Put: &types.Put{
					TableName: aws.String(d.table),
					Item: map[string]types.AttributeValue{
						"pk": sAttr(collectionNamePK(name)),
						"sk": sAttr(metaSK),
						"id": sAttr(id),
					},
					ConditionExpression: aws.String("attribute_not_exists(pk)"),
				},
			},
			types.TransactWriteItem{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key: map[string]types.AttributeValue{
						"pk": sAttr(collectionNamePK(oldName)),
						"sk": sAttr(metaSK),
					},
				},
			},
		)
	}

	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	if err != nil {
		var canceled *types.TransactionCanceledException
		if errors.As(err, &canceled) {
			if len(canceled.CancellationReasons) > 0 {
				reason := canceled.CancellationReasons[0]
				if reason.Code != nil && *reason.Code == "ConditionalCheckFailed" {
					return ErrNotFound
				}
			}
			return ErrConflict
		}
		return err
	}
	return nil
}

// DeleteCollection removes the collection, its name lookup item and all records.
func (d *Dynamo) DeleteCollection(ctx context.Context, id, name string) error {
	if err := d.DeleteRecords(ctx, id); err != nil {
		return err
	}
	_, err := d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key: map[string]types.AttributeValue{
						"pk": sAttr(collectionPK(id)),
						"sk": sAttr(metaSK),
					},
				},
			},
			{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key: map[string]types.AttributeValue{
						"pk": sAttr(collectionNamePK(name)),
						"sk": sAttr(metaSK),
					},
				},
			},
		},
	})
	if err != nil {
		var canceled *types.TransactionCanceledException
		if errors.As(err, &canceled) {
			return nil // already deleted
		}
		return err
	}
	return nil
}

// ListCollections scans the collection metadata items (strongly consistent).
func (d *Dynamo) ListCollections(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]any
	var startKey map[string]types.AttributeValue

	for {
		res, err := d.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:         aws.String(d.table),
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: startKey,
			ExpressionAttributeNames: map[string]string{
				"#pk": "pk",
				"#sk": "sk",
			},
			FilterExpression: aws.String("#sk = :meta AND begins_with(#pk, :prefix)"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":meta":   sAttr(metaSK),
				":prefix": sAttr("collection#"),
			},
		})
		if err != nil {
			return nil, err
		}
		for _, item := range res.Items {
			col, err := decodeData(item, "data")
			if err != nil {
				return nil, err
			}
			out = append(out, col)
		}
		if len(res.LastEvaluatedKey) == 0 {
			break
		}
		startKey = res.LastEvaluatedKey
	}
	return out, nil
}
