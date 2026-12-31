package store

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const logTTLAttribute = "expiresAt"

// ensureTTL enables TTL on the log expiration attribute and waits for it to
// become active. Existing tables with TTL on another attribute are rejected
// rather than silently rewriting an unrelated retention policy.
func (d *Dynamo) ensureTTL(ctx context.Context) error {
	out, err := d.client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		if isUnknownOperation(err) {
			return nil
		}
		return fmt.Errorf("describe TTL for table %q: %w", d.table, err)
	}
	desc := out.TimeToLiveDescription
	if desc != nil {
		switch desc.TimeToLiveStatus {
		case types.TimeToLiveStatusEnabled:
			if aws.ToString(desc.AttributeName) == logTTLAttribute {
				return nil
			}
			return fmt.Errorf("table %q has TTL enabled on attribute %q instead of %q", d.table, aws.ToString(desc.AttributeName), logTTLAttribute)
		case types.TimeToLiveStatusEnabling:
			if aws.ToString(desc.AttributeName) != logTTLAttribute {
				return fmt.Errorf("table %q is enabling TTL on attribute %q instead of %q", d.table, aws.ToString(desc.AttributeName), logTTLAttribute)
			}
			return d.waitTTLEnabled(ctx)
		}
	}
	_, err = d.client.UpdateTimeToLive(ctx, &dynamodb.UpdateTimeToLiveInput{
		TableName: aws.String(d.table),
		TimeToLiveSpecification: &types.TimeToLiveSpecification{
			AttributeName: aws.String(logTTLAttribute),
			Enabled:       aws.Bool(true),
		},
	})
	if err != nil {
		if isUnknownOperation(err) {
			return nil
		}
		return fmt.Errorf("enable TTL on table %q: %w", d.table, err)
	}
	return d.waitTTLEnabled(ctx)
}

func (d *Dynamo) waitTTLEnabled(ctx context.Context) error {
	deadline := time.Now().Add(d.waitTimeout)
	for {
		out, err := d.client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{
			TableName: aws.String(d.table),
		})
		if err == nil && out.TimeToLiveDescription != nil &&
			out.TimeToLiveDescription.TimeToLiveStatus == types.TimeToLiveStatusEnabled &&
			aws.ToString(out.TimeToLiveDescription.AttributeName) == logTTLAttribute {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("TTL for table %q did not become enabled in time", d.table)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
