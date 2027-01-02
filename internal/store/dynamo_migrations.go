package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	migrationPK = "schema_migrations"

	MigrationStatusApplying = "applying"
	MigrationStatusApplied  = "applied"
	MigrationStatusFailed   = "failed"
)

// MigrationMetadata records the durable state of one schema migration.
// Timestamps are UTC and are omitted when the corresponding phase has not
// started or completed.
type MigrationMetadata struct {
	Version           int64      `json:"version"`
	Filename          string     `json:"filename"`
	Checksum          string     `json:"checksum"`
	ChecksumAlgorithm string     `json:"checksumAlg"`
	Status            string     `json:"status"`
	Attempts          int64      `json:"attempts"`
	StartedAt         *time.Time `json:"startedAt,omitempty"`
	UpdatedAt         *time.Time `json:"updatedAt,omitempty"`
	AppliedAt         *time.Time `json:"appliedAt,omitempty"`
	Error             string     `json:"error,omitempty"`
}

func migrationSK(version int64) string { return fmt.Sprintf("v.%018d", version) }

func migrationKey(version int64) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"pk": sAttr(migrationPK),
		"sk": sAttr(migrationSK(version)),
	}
}

func migrationItem(m MigrationMetadata) (map[string]types.AttributeValue, error) {
	if m.Version <= 0 {
		return nil, errors.New("migration version must be positive")
	}
	if m.Status != MigrationStatusApplying && m.Status != MigrationStatusApplied && m.Status != MigrationStatusFailed {
		return nil, fmt.Errorf("invalid migration status %q", m.Status)
	}
	if m.Checksum == "" {
		return nil, errors.New("migration checksum is required")
	}
	algorithm := m.ChecksumAlgorithm
	if algorithm == "" {
		algorithm = "sha256"
	}
	item := migrationKey(m.Version)
	item["version"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(m.Version, 10)}
	item["checksum"] = sAttr(m.Checksum)
	item["checksumAlg"] = sAttr(algorithm)
	item["status"] = sAttr(m.Status)
	item["attempts"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(m.Attempts, 10)}
	if m.Filename != "" {
		item["filename"] = sAttr(m.Filename)
	}
	if m.Error != "" {
		item["error"] = sAttr(m.Error)
	}
	putMigrationTime(item, "startedAt", m.StartedAt)
	putMigrationTime(item, "updatedAt", m.UpdatedAt)
	putMigrationTime(item, "appliedAt", m.AppliedAt)
	return item, nil
}

func putMigrationTime(item map[string]types.AttributeValue, key string, value *time.Time) {
	if value != nil && !value.IsZero() {
		item[key] = sAttr(value.UTC().Format(time.RFC3339Nano))
	}
}

func parseMigrationTime(item map[string]types.AttributeValue, key string) *time.Time {
	raw := attrString(item, key)
	if raw == "" {
		return nil
	}
	value, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return nil
	}
	value = value.UTC()
	return &value
}

func decodeMigration(item map[string]types.AttributeValue) (MigrationMetadata, error) {
	version := attrString(item, "version")
	if version == "" {
		if av, ok := item["version"].(*types.AttributeValueMemberN); ok {
			version = av.Value
		}
	}
	v, err := strconv.ParseInt(version, 10, 64)
	if err != nil || v <= 0 {
		return MigrationMetadata{}, fmt.Errorf("invalid migration version %q", version)
	}
	attempts := int64(0)
	if av, ok := item["attempts"].(*types.AttributeValueMemberN); ok {
		attempts, err = strconv.ParseInt(av.Value, 10, 64)
		if err != nil || attempts < 0 {
			return MigrationMetadata{}, fmt.Errorf("invalid migration attempts for version %d", v)
		}
	}
	return MigrationMetadata{
		Version:           v,
		Filename:          attrString(item, "filename"),
		Checksum:          attrString(item, "checksum"),
		ChecksumAlgorithm: attrString(item, "checksumAlg"),
		Status:            attrString(item, "status"),
		Attempts:          attempts,
		StartedAt:         parseMigrationTime(item, "startedAt"),
		UpdatedAt:         parseMigrationTime(item, "updatedAt"),
		AppliedAt:         parseMigrationTime(item, "appliedAt"),
		Error:             attrString(item, "error"),
	}, nil
}

// ListMigrationMetadata reads all migration records with strong consistency.
func (d *Dynamo) ListMigrationMetadata(ctx context.Context) ([]MigrationMetadata, error) {
	items := make([]MigrationMetadata, 0)
	var startKey map[string]types.AttributeValue
	for {
		out, err := d.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(d.table),
			KeyConditionExpression: aws.String("#pk = :pk"),
			ExpressionAttributeNames: map[string]string{
				"#pk": "pk",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk": sAttr(migrationPK),
			},
			ExclusiveStartKey: startKey,
			ConsistentRead:    aws.Bool(true),
		})
		if err != nil {
			return nil, err
		}
		for _, item := range out.Items {
			m, err := decodeMigration(item)
			if err != nil {
				return nil, err
			}
			items = append(items, m)
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Version < items[j].Version })
	return items, nil
}

// GetMigrationMetadata reads one migration record with strong consistency.
func (d *Dynamo) GetMigrationMetadata(ctx context.Context, version int64) (MigrationMetadata, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.table),
		Key:            migrationKey(version),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return MigrationMetadata{}, err
	}
	if len(out.Item) == 0 {
		return MigrationMetadata{}, ErrMigrationNotFound
	}
	return decodeMigration(out.Item)
}

// PutMigrationStatus creates or conditionally advances a migration record.
// expectedStatus must be empty for the first write; otherwise the existing
// status and checksum must match, preventing an applied record from changing.
func (d *Dynamo) PutMigrationStatus(ctx context.Context, metadata MigrationMetadata, expectedStatus string) error {
	item, err := migrationItem(metadata)
	if err != nil {
		return err
	}
	put := &types.Put{TableName: aws.String(d.table), Item: item}
	if expectedStatus == "" {
		put.ConditionExpression = aws.String("attribute_not_exists(#pk)")
		put.ExpressionAttributeNames = map[string]string{"#pk": "pk"}
	} else if expectedStatus == MigrationStatusFailed || expectedStatus == MigrationStatusApplying {
		// The lease serializes recovery. Failed/interrupted migrations may be
		// corrected and retried with a new checksum; applied migrations remain
		// immutable and use the stricter checksum condition below.
		put.ConditionExpression = aws.String("#status = :expected")
		put.ExpressionAttributeNames = map[string]string{"#status": "status"}
		put.ExpressionAttributeValues = map[string]types.AttributeValue{
			":expected": sAttr(expectedStatus),
		}
	} else {
		put.ConditionExpression = aws.String("#checksum = :checksum AND #status = :expected")
		put.ExpressionAttributeNames = map[string]string{"#checksum": "checksum", "#status": "status"}
		put.ExpressionAttributeValues = map[string]types.AttributeValue{
			":checksum": sAttr(metadata.Checksum),
			":expected": sAttr(expectedStatus),
		}
	}
	_, err = d.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(d.table), Item: item, ConditionExpression: put.ConditionExpression, ExpressionAttributeNames: put.ExpressionAttributeNames, ExpressionAttributeValues: put.ExpressionAttributeValues})
	if err != nil {
		var conditional *types.ConditionalCheckFailedException
		if errors.As(err, &conditional) {
			return ErrMigrationConflict
		}
		return err
	}
	return nil
}
