package store

import (
	"context"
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
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		Key:            d.settingsKey(),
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
	return item, nil
}

// PutSettingsWithLog atomically persists overrides and their audit log entry.
func (d *Dynamo) PutSettingsWithLog(ctx context.Context, settings, entry map[string]any, created, expires time.Time) error {
	settingsItem, err := d.settingsItem(settings)
	if err != nil {
		return err
	}
	logItem, err := d.logItem(entry, created, expires)
	if err != nil {
		return err
	}
	_, err = d.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{
		TransactItems: []types.TransactWriteItem{
			{Put: &types.Put{TableName: aws.String(d.table), Item: settingsItem}},
			{Put: &types.Put{TableName: aws.String(d.table), Item: logItem}},
		},
	})
	return err
}
