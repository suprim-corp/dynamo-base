package store

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func oauth2LinkPK(collectionID, provider, subject string) string {
	return "oauth2_link#" + collectionID + "#" + provider + "#" + encodeOAuth2Subject(subject)
}

func oauth2RecordPK(collectionID, recordID string) string {
	return "oauth2_record#" + collectionID + "#" + recordID
}

func oauth2RecordLinkSK(provider, subject string) string {
	return "oauth2_link#" + provider + "#" + encodeOAuth2Subject(subject)
}

func encodeOAuth2Subject(subject string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(subject))
}

func oauth2LinkPrefix(collectionID string) string {
	return "oauth2_link#" + collectionID + "#"
}

func oauth2RecordPrefix(collectionID string) string {
	return "oauth2_record#" + collectionID + "#"
}

func oauth2LinkKey(collectionID, provider, subject string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"pk": sAttr(oauth2LinkPK(collectionID, provider, subject)),
		"sk": sAttr(metaSK),
	}
}

func (d *Dynamo) oauth2LinkItem(collectionID, provider, subject, recordID string) (map[string]types.AttributeValue, error) {
	data, err := toAttr(map[string]any{
		"collectionId":   collectionID,
		"provider":       provider,
		"providerUserId": subject,
		"recordId":       recordID,
		"createdAt":      time.Now().UTC().Format("2006-01-02 15:04:05.000Z"),
	})
	if err != nil {
		return nil, err
	}
	return map[string]types.AttributeValue{
		"pk":   sAttr(oauth2LinkPK(collectionID, provider, subject)),
		"sk":   sAttr(metaSK),
		"data": data,
	}, nil
}

func (d *Dynamo) oauth2RecordLinkItem(collectionID, provider, subject, recordID string) (map[string]types.AttributeValue, error) {
	data, err := toAttr(map[string]any{
		"collectionId":   collectionID,
		"provider":       provider,
		"providerUserId": subject,
		"recordId":       recordID,
	})
	if err != nil {
		return nil, err
	}
	return map[string]types.AttributeValue{
		"pk":   sAttr(oauth2RecordPK(collectionID, recordID)),
		"sk":   sAttr(oauth2RecordLinkSK(provider, subject)),
		"data": data,
	}, nil
}

// GetOAuth2Link resolves a provider subject to its linked auth record.
func (d *Dynamo) GetOAuth2Link(ctx context.Context, collectionID, provider, providerUserID string) (map[string]any, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		Key:            oauth2LinkKey(collectionID, provider, providerUserID),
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

// PutOAuth2LinkIfAbsent atomically records a unique provider-subject link and
// its reverse lookup item. It returns ErrConflict when the subject is already
// linked to another record.
func (d *Dynamo) PutOAuth2LinkIfAbsent(ctx context.Context, collectionID, provider, providerUserID, recordID string) error {
	linkItem, err := d.oauth2LinkItem(collectionID, provider, providerUserID, recordID)
	if err != nil {
		return err
	}
	reverseItem, err := d.oauth2RecordLinkItem(collectionID, provider, providerUserID, recordID)
	if err != nil {
		return err
	}
	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{
				Put: &types.Put{
					TableName:           aws.String(d.table),
					Item:                linkItem,
					ConditionExpression: aws.String("attribute_not_exists(pk)"),
				},
			},
			{
				Put: &types.Put{
					TableName: aws.String(d.table),
					Item:      reverseItem,
				},
			},
		},
	})
	if err == nil {
		return nil
	}
	var canceled *types.TransactionCanceledException
	if errors.As(err, &canceled) {
		if len(canceled.CancellationReasons) > 0 {
			reason := canceled.CancellationReasons[0]
			if reason.Code != nil && *reason.Code == "ConditionalCheckFailed" {
				return ErrConflict
			}
		}
	}
	return err
}

// DeleteOAuth2Link removes a provider-subject link and its reverse item.
func (d *Dynamo) DeleteOAuth2Link(ctx context.Context, collectionID, provider, providerUserID string) error {
	link, err := d.GetOAuth2Link(ctx, collectionID, provider, providerUserID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	recordID := fmt.Sprint(link["recordId"])
	if recordID == "" || recordID == "<nil>" {
		return nil
	}
	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key:       oauth2LinkKey(collectionID, provider, providerUserID),
				},
			},
			{
				Delete: &types.Delete{
					TableName: aws.String(d.table),
					Key: map[string]types.AttributeValue{
						"pk": sAttr(oauth2RecordPK(collectionID, recordID)),
						"sk": sAttr(oauth2RecordLinkSK(provider, providerUserID)),
					},
				},
			},
		},
	})
	return err
}

// DeleteOAuth2LinksForRecord removes all provider links belonging to a record.
func (d *Dynamo) DeleteOAuth2LinksForRecord(ctx context.Context, collectionID, recordID string) error {
	var keys []map[string]types.AttributeValue
	var startKey map[string]types.AttributeValue
	for {
		out, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			KeyConditionExpression: aws.String("#pk = :pk AND begins_with(#sk, :prefix)"),
			ExpressionAttributeNames: map[string]string{
				"#pk": "pk",
				"#sk": "sk",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk":     sAttr(oauth2RecordPK(collectionID, recordID)),
				":prefix": sAttr("oauth2_link#"),
			},
			ConsistentRead:    aws.Bool(true),
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return err
		}
		for _, item := range out.Items {
			link, err := decodeData(item, "data")
			if err != nil {
				return err
			}
			provider := strValue(link["provider"])
			subject := strValue(link["providerUserId"])
			if provider == "" || subject == "" {
				continue
			}
			keys = append(keys,
				map[string]types.AttributeValue{
					"pk": sAttr(attrString(item, "pk")),
					"sk": sAttr(attrString(item, "sk")),
				},
				oauth2LinkKey(collectionID, provider, subject),
			)
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	return d.batchDeleteKeys(ctx, keys)
}

// DeleteOAuth2LinksForCollection removes every OAuth2 link in a collection.
func (d *Dynamo) DeleteOAuth2LinksForCollection(ctx context.Context, collectionID string) error {
	var keys []map[string]types.AttributeValue
	prefixes := []string{oauth2LinkPrefix(collectionID), oauth2RecordPrefix(collectionID)}
	err := d.scanPrefixes(ctx, prefixes, true, func(item map[string]types.AttributeValue) error {
		pk := attrString(item, "pk")
		sk := attrString(item, "sk")
		if pk == "" || sk == "" {
			return nil
		}
		keys = append(keys, map[string]types.AttributeValue{"pk": sAttr(pk), "sk": sAttr(sk)})
		return nil
	})
	if err != nil {
		return err
	}
	return d.batchDeleteKeys(ctx, keys)
}

func strValue(v any) string {
	s, _ := v.(string)
	return s
}
