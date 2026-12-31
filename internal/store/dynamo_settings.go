package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const settingsPK = "settings#singleton"

func (d *Dynamo) settingsKey() map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"pk": sAttr(settingsPK),
		"sk": sAttr(metaSK),
	}
}

// GetSettings returns the persisted non-secret settings overrides. A missing
// item means no overrides have been saved and returns ErrNotFound.
func (d *Dynamo) GetSettings(ctx context.Context) (map[string]any, error) {
	data, _, err := d.GetSettingsWithRev(ctx)
	return data, err
}

// GetSettingsWithRev returns the overrides and their CAS revision.
func (d *Dynamo) GetSettingsWithRev(ctx context.Context) (map[string]any, string, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		Key:            d.settingsKey(),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, "", err
	}
	if len(out.Item) == 0 {
		return nil, "", ErrNotFound
	}
	data, err := decodeData(out.Item, "data")
	if err != nil {
		return nil, "", err
	}
	return data, attrString(out.Item, "rev"), nil
}

// PutSettings stores the complete settings override map.
func (d *Dynamo) PutSettings(ctx context.Context, settings map[string]any) error {
	item, err := d.settingsItem(settings)
	if err != nil {
		return err
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item:      item,
	})
	return err
}

func (d *Dynamo) settingsItem(settings map[string]any) (map[string]types.AttributeValue, error) {
	data, err := toAttr(settings)
	if err != nil {
		return nil, err
	}
	item := d.settingsKey()
	item["data"] = data
	item["rev"] = sAttr(newSettingsRev())
	return item, nil
}

func newSettingsRev() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("rev%d", time.Now().UnixNano())
	}
	return "rev_" + hex.EncodeToString(buf[:])
}

// PutSettingsWithLog atomically persists overrides and their audit log entry,
// requiring expectedRev to match unless expectedRev is empty (no item yet).
func (d *Dynamo) PutSettingsWithLog(ctx context.Context, settings, entry map[string]any, created, expires time.Time, expectedRev string) error {
	settingsItem, err := d.settingsItem(settings)
	if err != nil {
		return err
	}
	logItem, err := d.logItem(entry, created, expires)
	if err != nil {
		return err
	}
	put := &types.Put{TableName: aws.String(d.table), Item: settingsItem}
	if expectedRev == "" {
		put.ConditionExpression = aws.String("attribute_not_exists(#pk) OR (attribute_exists(#pk) AND attribute_not_exists(#rev))")
		put.ExpressionAttributeNames = map[string]string{"#pk": "pk", "#rev": "rev"}
	} else {
		put.ConditionExpression = aws.String("#rev = :rev")
		put.ExpressionAttributeNames = map[string]string{"#rev": "rev"}
		put.ExpressionAttributeValues = map[string]types.AttributeValue{":rev": sAttr(expectedRev)}
	}
	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: put},
			{Put: &types.Put{TableName: aws.String(d.table), Item: logItem}},
		},
	})
	if err != nil {
		var canceled *types.TransactionCanceledException
		if errors.As(err, &canceled) {
			for _, reason := range canceled.CancellationReasons {
				if reason.Code != nil && *reason.Code == "ConditionalCheckFailed" {
					return ErrConflict
				}
			}
		}
		return err
	}
	return nil
}
