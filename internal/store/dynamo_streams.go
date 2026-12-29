package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/dynamodbstreams"
	streamtypes "github.com/aws/aws-sdk-go-v2/service/dynamodbstreams/types"
)

// StreamShard describes one shard of the table's DynamoDB stream.
type StreamShard struct {
	ID                     string
	ParentID               string
	StartingSequenceNumber string
	EndingSequenceNumber   string
}

// Closed reports whether the shard has an ending sequence number, meaning no
// more records will be written to it.
func (s StreamShard) Closed() bool {
	return s.EndingSequenceNumber != ""
}

// StreamStart selects the initial position of a shard iterator.
type StreamStart string

const (
	StreamStartLatest        StreamStart = "LATEST"
	StreamStartTrimHorizon   StreamStart = "TRIM_HORIZON"
	StreamStartAfterSequence StreamStart = "AFTER_SEQUENCE_NUMBER"
	StreamStartAtSequence    StreamStart = "AT_SEQUENCE_NUMBER"
)

// StreamRecord is a decoded record-level change from the table stream.
// Collection metadata, index entries and checkpoints are filtered out.
type StreamRecord struct {
	EventID        string
	EventName      string
	SequenceNumber string
	CollectionID   string
	RecordID       string
	NewRecord      map[string]any
	OldRecord      map[string]any
	// CreatedAt is DynamoDB's approximate event timestamp for lag metrics.
	CreatedAt time.Time
}

// StreamARN returns the table's current stream ARN. It always asks the table
// so an externally disabled and re-enabled stream is picked up instead of
// serving a stale cached ARN.
func (d *Dynamo) StreamARN(ctx context.Context) (string, error) {
	out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		return "", fmt.Errorf("describe table %q: %w", d.table, err)
	}
	spec := out.Table.StreamSpecification
	if spec == nil || !aws.ToBool(spec.StreamEnabled) {
		return "", fmt.Errorf("table %q has no stream enabled", d.table)
	}
	arn := aws.ToString(out.Table.LatestStreamArn)
	if arn == "" {
		return "", fmt.Errorf("table %q has no stream ARN yet", d.table)
	}
	return arn, nil
}

// DescribeStreamShards lists all current stream shards, following pagination.
func (d *Dynamo) DescribeStreamShards(ctx context.Context) ([]StreamShard, error) {
	arn, err := d.StreamARN(ctx)
	if err != nil {
		return nil, err
	}
	var out []StreamShard
	var exclusive *string
	for {
		res, err := d.streamClient.DescribeStream(ctx, &dynamodbstreams.DescribeStreamInput{
			StreamArn:             aws.String(arn),
			ExclusiveStartShardId: exclusive,
		})
		if err != nil {
			return nil, fmt.Errorf("describe stream: %w", err)
		}
		desc := res.StreamDescription
		if desc == nil {
			return nil, errors.New("describe stream: missing description")
		}
		if desc.StreamStatus != streamtypes.StreamStatusEnabled {
			return nil, fmt.Errorf("stream status is %s", desc.StreamStatus)
		}
		for _, sh := range desc.Shards {
			if sh.ShardId == nil || *sh.ShardId == "" {
				continue
			}
			shard := StreamShard{
				ID:       *sh.ShardId,
				ParentID: aws.ToString(sh.ParentShardId),
			}
			if sh.SequenceNumberRange != nil {
				shard.StartingSequenceNumber = aws.ToString(sh.SequenceNumberRange.StartingSequenceNumber)
				shard.EndingSequenceNumber = aws.ToString(sh.SequenceNumberRange.EndingSequenceNumber)
			}
			out = append(out, shard)
		}
		if aws.ToString(desc.LastEvaluatedShardId) == "" {
			return out, nil
		}
		exclusive = desc.LastEvaluatedShardId
	}
}

// StreamShardIterator creates a shard iterator at the requested start mode.
// Sequence-based modes require a non-empty sequence number; position-based
// modes ignore it.
func (d *Dynamo) StreamShardIterator(ctx context.Context, shardID, sequence string, start StreamStart) (string, error) {
	arn, err := d.StreamARN(ctx)
	if err != nil {
		return "", err
	}
	input := &dynamodbstreams.GetShardIteratorInput{
		StreamArn: aws.String(arn),
		ShardId:   aws.String(shardID),
	}
	switch start {
	case StreamStartTrimHorizon:
		input.ShardIteratorType = streamtypes.ShardIteratorTypeTrimHorizon
	case StreamStartAfterSequence:
		if sequence == "" {
			return "", errors.New("get shard iterator: AFTER_SEQUENCE_NUMBER requires a sequence number")
		}
		input.ShardIteratorType = streamtypes.ShardIteratorTypeAfterSequenceNumber
		input.SequenceNumber = aws.String(sequence)
	case StreamStartAtSequence:
		if sequence == "" {
			return "", errors.New("get shard iterator: AT_SEQUENCE_NUMBER requires a sequence number")
		}
		input.ShardIteratorType = streamtypes.ShardIteratorTypeAtSequenceNumber
		input.SequenceNumber = aws.String(sequence)
	default:
		input.ShardIteratorType = streamtypes.ShardIteratorTypeLatest
	}
	res, err := d.streamClient.GetShardIterator(ctx, input)
	if err != nil {
		return "", fmt.Errorf("get shard iterator: %w", err)
	}
	if res.ShardIterator == nil || *res.ShardIterator == "" {
		return "", errors.New("get shard iterator: empty iterator")
	}
	return *res.ShardIterator, nil
}

// GetStreamRecords polls one shard iterator once and decodes record-level
// changes. It returns the next iterator (empty when the shard is closed).
func (d *Dynamo) GetStreamRecords(ctx context.Context, iterator string) ([]StreamRecord, string, error) {
	res, err := d.streamClient.GetRecords(ctx, &dynamodbstreams.GetRecordsInput{
		ShardIterator: aws.String(iterator),
		Limit:         aws.Int32(100),
	})
	if err != nil {
		return nil, "", err
	}
	out := make([]StreamRecord, 0, len(res.Records))
	for _, raw := range res.Records {
		rec, ok, err := decodeStreamRecord(raw)
		if err != nil {
			return nil, "", err
		}
		if ok {
			out = append(out, rec)
		}
	}
	return out, aws.ToString(res.NextShardIterator), nil
}

// GetStreamCheckpoint returns the last processed sequence number for a shard
// within a consumer instance scope.
func (d *Dynamo) GetStreamCheckpoint(ctx context.Context, scope, shardID string) (string, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.table),
		Key: map[string]types.AttributeValue{
			"pk": sAttr(streamCheckpointPK(scope, shardID)),
			"sk": sAttr(metaSK),
		},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return "", err
	}
	if len(out.Item) == 0 {
		return "", ErrNotFound
	}
	seq := attrString(out.Item, "seq")
	if seq == "" {
		return "", ErrNotFound
	}
	return seq, nil
}

// PutStreamCheckpoint saves the last processed sequence number for a shard
// within a consumer instance scope.
func (d *Dynamo) PutStreamCheckpoint(ctx context.Context, scope, shardID, sequence string) error {
	_, err := d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(d.table),
		Item: map[string]types.AttributeValue{
			"pk":      sAttr(streamCheckpointPK(scope, shardID)),
			"sk":      sAttr(metaSK),
			"seq":     sAttr(sequence),
			"updated": sAttr(time.Now().UTC().Format("2006-01-02 15:04:05.000Z")),
		},
	})
	return err
}

func streamCheckpointPK(scope, shardID string) string {
	return "stream_checkpoint#" + scope + "#" + shardID
}
