package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	migrationLockPK       = "schema_migration_lock"
	migrationLockSK       = "meta"
	defaultMigrationLease = 120 * time.Second
)

// MigrationLock describes the current migration lease. LeaseUntil is the
// client-observed expiry; callers must treat it as stale at or before now.
type MigrationLock struct {
	Owner      string    `json:"owner"`
	Operation  string    `json:"operation"`
	Version    int64     `json:"version"`
	AcquiredAt time.Time `json:"acquiredAt"`
	LeaseUntil time.Time `json:"leaseUntil"`
	Hostname   string    `json:"hostname,omitempty"`
}

func migrationLockKey() map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"pk": sAttr(migrationLockPK), "sk": sAttr(migrationLockSK)}
}

func migrationLockMillis(t time.Time) string {
	return strconv.FormatInt(t.UTC().UnixMilli(), 10)
}

func newMigrationOwner() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("migration-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// AcquireMigrationLock atomically creates or takes over an expired lease.
// The returned owner token must be passed to renew and release operations.
func (d *Dynamo) AcquireMigrationLock(ctx context.Context, operation string, version int64, hostname string, lease time.Duration) (MigrationLock, error) {
	if lease <= 0 {
		lease = defaultMigrationLease
	}
	now := time.Now().UTC()
	lock := MigrationLock{Owner: newMigrationOwner(), Operation: operation, Version: version, AcquiredAt: now, LeaseUntil: now.Add(lease), Hostname: hostname}
	item := migrationLockKey()
	item["owner"] = sAttr(lock.Owner)
	item["operation"] = sAttr(lock.Operation)
	item["version"] = &types.AttributeValueMemberN{Value: strconv.FormatInt(lock.Version, 10)}
	item["acquiredAt"] = &types.AttributeValueMemberN{Value: migrationLockMillis(lock.AcquiredAt)}
	item["leaseUntil"] = &types.AttributeValueMemberN{Value: migrationLockMillis(lock.LeaseUntil)}
	if lock.Hostname != "" {
		item["hostname"] = sAttr(lock.Hostname)
	}
	_, err := d.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(d.table),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(#pk) OR #leaseUntil <= :now"),
		ExpressionAttributeNames: map[string]string{
			"#pk": "pk", "#leaseUntil": "leaseUntil",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now": &types.AttributeValueMemberN{Value: migrationLockMillis(now)},
		},
	})
	if err != nil {
		var conditional *types.ConditionalCheckFailedException
		if errors.As(err, &conditional) {
			return MigrationLock{}, ErrMigrationConflict
		}
		return MigrationLock{}, err
	}
	return lock, nil
}

// RenewMigrationLock extends a lease only when its owner still holds it.
func (d *Dynamo) RenewMigrationLock(ctx context.Context, owner string, lease time.Duration) error {
	if owner == "" {
		return ErrMigrationConflict
	}
	if lease <= 0 {
		lease = defaultMigrationLease
	}
	now := time.Now().UTC()
	_, err := d.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                aws.String(d.table),
		Key:                      migrationLockKey(),
		UpdateExpression:         aws.String("SET #leaseUntil = :leaseUntil"),
		ConditionExpression:      aws.String("#owner = :owner AND #leaseUntil > :now"),
		ExpressionAttributeNames: map[string]string{"#leaseUntil": "leaseUntil", "#owner": "owner"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":leaseUntil": &types.AttributeValueMemberN{Value: migrationLockMillis(now.Add(lease))},
			":now":        &types.AttributeValueMemberN{Value: migrationLockMillis(now)},
			":owner":      sAttr(owner),
		},
	})
	if err != nil {
		var conditional *types.ConditionalCheckFailedException
		if errors.As(err, &conditional) {
			return ErrMigrationConflict
		}
		return err
	}
	return nil
}

// ReleaseMigrationLock removes the lease only when its owner still holds it.
func (d *Dynamo) ReleaseMigrationLock(ctx context.Context, owner string) error {
	if owner == "" {
		return ErrMigrationConflict
	}
	_, err := d.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                 aws.String(d.table),
		Key:                       migrationLockKey(),
		ConditionExpression:       aws.String("#owner = :owner"),
		ExpressionAttributeNames:  map[string]string{"#owner": "owner"},
		ExpressionAttributeValues: map[string]types.AttributeValue{":owner": sAttr(owner)},
	})
	if err != nil {
		var conditional *types.ConditionalCheckFailedException
		if errors.As(err, &conditional) {
			return ErrMigrationConflict
		}
		return err
	}
	return nil
}

// GetMigrationLock reads the lease with strong consistency.
func (d *Dynamo) GetMigrationLock(ctx context.Context) (MigrationLock, error) {
	out, err := d.client.GetItem(ctx, &dynamodb.GetItemInput{TableName: aws.String(d.table), Key: migrationLockKey(), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return MigrationLock{}, err
	}
	if len(out.Item) == 0 {
		return MigrationLock{}, ErrNotFound
	}
	lock := MigrationLock{Owner: attrString(out.Item, "owner"), Operation: attrString(out.Item, "operation"), Hostname: attrString(out.Item, "hostname")}
	var parseErr error
	lock.Version, parseErr = lockNumber(out.Item, "version")
	if parseErr != nil {
		return MigrationLock{}, parseErr
	}
	acquired, err := lockTime(out.Item, "acquiredAt")
	if err != nil {
		return MigrationLock{}, err
	}
	lock.AcquiredAt = acquired
	lock.LeaseUntil, err = lockTime(out.Item, "leaseUntil")
	if err != nil {
		return MigrationLock{}, err
	}
	if lock.Owner == "" {
		return MigrationLock{}, errors.New("migration lock is missing owner")
	}
	return lock, nil
}

func lockNumber(item map[string]types.AttributeValue, key string) (int64, error) {
	av, ok := item[key].(*types.AttributeValueMemberN)
	if !ok {
		return 0, fmt.Errorf("migration lock is missing numeric %q", key)
	}
	v, err := strconv.ParseInt(av.Value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid migration lock %s %q", key, av.Value)
	}
	return v, nil
}

func lockTime(item map[string]types.AttributeValue, key string) (time.Time, error) {
	v, err := lockNumber(item, key)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(v).UTC(), nil
}
