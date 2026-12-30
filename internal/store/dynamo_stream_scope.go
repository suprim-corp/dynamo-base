package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// EnsureStreamScopeStart records the first time a stream consumer scope starts.
// It returns the stored start time and whether this call created the marker.
func (d *Dynamo) EnsureStreamScopeStart(ctx context.Context, scope string, startedAt time.Time) (time.Time, bool, error) {
	value := startedAt.UTC().Format(time.RFC3339Nano)
	_, err := d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item: map[string]types.AttributeValue{
			"pk":         sAttr(streamScopePK(scope)),
			"sk":         sAttr(metaSK),
			"started_at": sAttr(value),
		},
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	})
	if err == nil {
		return startedAt.UTC(), true, nil
	}
	var conditional *types.ConditionalCheckFailedException
	if !errors.As(err, &conditional) {
		return time.Time{}, false, fmt.Errorf("save stream scope start: %w", err)
	}
	existing, gerr := d.GetStreamScopeStart(ctx, scope)
	return existing, false, gerr
}

// GetStreamScopeStart returns the persisted scope start time.
func (d *Dynamo) GetStreamScopeStart(ctx context.Context, scope string) (time.Time, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(streamScopePK(scope)),
			"sk": sAttr(metaSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return time.Time{}, err
	}
	if len(out.Item) == 0 {
		return time.Time{}, ErrNotFound
	}
	raw := attrString(out.Item, "started_at")
	started, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse stream scope start %q: %w", raw, err)
	}
	return started, nil
}

func streamScopePK(scope string) string { return "stream_scope#" + scope }

// GetStreamCheckpoint returns the last processed sequence number for a shard
// within a consumer instance scope.
func (d *Dynamo) GetStreamCheckpoint(ctx context.Context, scope, shardID string) (string, error) {
	seq, _, err := d.GetStreamCheckpointState(ctx, scope, shardID)
	return seq, err
}

// GetStreamCheckpointState returns the last processed sequence number and when
// that checkpoint was saved. Older checkpoint items without updated return a
// zero time.
func (d *Dynamo) GetStreamCheckpointState(ctx context.Context, scope, shardID string) (string, time.Time, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(streamCheckpointPK(scope, shardID)),
			"sk": sAttr(metaSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return "", time.Time{}, err
	}
	if len(out.Item) == 0 {
		return "", time.Time{}, ErrNotFound
	}
	seq := attrString(out.Item, "seq")
	if seq == "" {
		return "", time.Time{}, ErrNotFound
	}
	var updated time.Time
	if raw := attrString(out.Item, "updated"); raw != "" {
		if parsed, perr := time.Parse(checkpointTimeLayout, raw); perr == nil {
			updated = parsed
		}
	}
	return seq, updated, nil
}

const checkpointTimeLayout = "2006-01-02 15:04:05.000Z"

// PutStreamCheckpoint saves the last processed sequence number for a shard
// within a consumer instance scope.
func (d *Dynamo) PutStreamCheckpoint(ctx context.Context, scope, shardID, sequence string) error {
	_, err := d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item: map[string]types.AttributeValue{
			"pk":      sAttr(streamCheckpointPK(scope, shardID)),
			"sk":      sAttr(metaSK),
			"seq":     sAttr(sequence),
			"updated": sAttr(time.Now().UTC().Format(checkpointTimeLayout)),
		},
	})
	return err
}

func streamCheckpointPK(scope, shardID string) string {
	return "stream_checkpoint#" + scope + "#" + shardID
}
