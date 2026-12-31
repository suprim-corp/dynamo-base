package store

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func authTokenPK(collectionID, recordID, tokenType string) string {
	return "auth_token#" + collectionID + "#" + recordID + "#" + tokenType
}

func authTokenScopePrefix(collectionID string) string {
	return "auth_token#" + collectionID + "#"
}

func (d *Dynamo) authTokenKey(collectionID, recordID, tokenType string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"pk": sAttr(authTokenPK(collectionID, recordID, tokenType)),
		"sk": sAttr(metaSK),
	}
}

// PutAuthToken stores the single active token for a record and flow type,
// replacing any previous token.
func (d *Dynamo) PutAuthToken(ctx context.Context, collectionID, recordID, tokenType string, token map[string]any) error {
	data, err := toAttr(token)
	if err != nil {
		return err
	}
	item := d.authTokenKey(collectionID, recordID, tokenType)
	item["data"] = data
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	})
	return err
}

// PutAuthTokenIfAbsent stores token only when no token item exists for the
// record and flow. It returns ErrConflict when another token already exists.
func (d *Dynamo) PutAuthTokenIfAbsent(ctx context.Context, collectionID, recordID, tokenType string, token map[string]any) error {
	data, err := toAttr(token)
	if err != nil {
		return err
	}
	item := d.authTokenKey(collectionID, recordID, tokenType)
	item["data"] = data
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err != nil {
		var condFailed *types.ConditionalCheckFailedException
		if errors.As(err, &condFailed) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// PutAuthTokenIfEtag replaces a token item only when its data.etag matches
// expectedEtag. It returns ErrConflict when the item is missing or changed.
func (d *Dynamo) PutAuthTokenIfEtag(ctx context.Context, collectionID, recordID, tokenType, expectedEtag string, token map[string]any) error {
	if expectedEtag == "" {
		return ErrConflict
	}
	data, err := toAttr(token)
	if err != nil {
		return err
	}
	item := d.authTokenKey(collectionID, recordID, tokenType)
	item["data"] = data
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                item,
		ConditionExpression: aws.String("attribute_exists(pk) AND #data.#etag = :etag"),
		ExpressionAttributeNames: map[string]string{
			"#data": "data",
			"#etag": "etag",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":etag": sAttr(expectedEtag),
		},
	})
	if err != nil {
		var condFailed *types.ConditionalCheckFailedException
		if errors.As(err, &condFailed) {
			return ErrConflict
		}
		return err
	}
	return nil
}

// GetAuthToken returns the active token item or ErrNotFound.
func (d *Dynamo) GetAuthToken(ctx context.Context, collectionID, recordID, tokenType string) (map[string]any, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		Key:            d.authTokenKey(collectionID, recordID, tokenType),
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

// ConsumeAuthToken deletes the token item only when its stored hash matches
// tokenHash, returning the old token data. It returns ErrNotFound when the
// token is missing, already consumed or does not match.
func (d *Dynamo) ConsumeAuthToken(ctx context.Context, collectionID, recordID, tokenType, tokenHash string) (map[string]any, error) {
	out, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           aws.String(d.table),
		Key:                 d.authTokenKey(collectionID, recordID, tokenType),
		ConditionExpression: aws.String("attribute_exists(pk) AND #data.#hash = :hash"),
		ExpressionAttributeNames: map[string]string{
			"#data": "data",
			"#hash": "tokenHash",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":hash": sAttr(tokenHash),
		},
		ReturnValues: types.ReturnValueAllOld,
	})
	if err != nil {
		var condFailed *types.ConditionalCheckFailedException
		if errors.As(err, &condFailed) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if out.Attributes == nil {
		return nil, ErrNotFound
	}
	return decodeData(out.Attributes, "data")
}

// DeleteAuthToken removes one token item. A missing item is not an error.
func (d *Dynamo) DeleteAuthToken(ctx context.Context, collectionID, recordID, tokenType string) error {
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(d.table),
		Key:       d.authTokenKey(collectionID, recordID, tokenType),
	})
	return err
}
