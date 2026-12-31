package store

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const logTTLAttribute = "expiresAt"

// ensureTTL enables TTL on the log expiration attribute, tolerates concurrent
// starters and transitional states, and skips non-fatal permission denials for
// read-only runtime roles.
func (d *Dynamo) ensureTTL(ctx context.Context) error {
	deadline := time.Now().Add(d.capabilityWait())
	for {
		out, err := d.client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{
			TableName: aws.String(d.table),
		})
		if err != nil {
			switch {
			case isUnknownOperation(err):
				return nil
			case isAccessDenied(err):
				log.Printf("[store] skip TTL setup on table %q: %v", d.table, err)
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
				if err := d.waitTTL(ctx, deadline, types.TimeToLiveStatusEnabled, logTTLAttribute); err != nil {
					return err
				}
				return nil
			case types.TimeToLiveStatusDisabling:
				if err := d.waitTTL(ctx, deadline, types.TimeToLiveStatusDisabled, ""); err != nil {
					return err
				}
				continue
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
			switch {
			case isUnknownOperation(err):
				return nil
			case isAccessDenied(err):
				log.Printf("[store] skip TTL setup on table %q: %v", d.table, err)
				return nil
			}
			if described, derr := d.client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{TableName: aws.String(d.table)}); derr == nil &&
				described.TimeToLiveDescription != nil {
				desc = described.TimeToLiveDescription
				attr := aws.ToString(desc.AttributeName)
				if attr == logTTLAttribute && (desc.TimeToLiveStatus == types.TimeToLiveStatusEnabled || desc.TimeToLiveStatus == types.TimeToLiveStatusEnabling) {
					if err := d.waitTTL(ctx, deadline, types.TimeToLiveStatusEnabled, logTTLAttribute); err != nil {
						return err
					}
					return nil
				}
				if desc.TimeToLiveStatus == types.TimeToLiveStatusDisabling {
					if err := d.waitTTL(ctx, deadline, types.TimeToLiveStatusDisabled, ""); err != nil {
						return err
					}
					continue
				}
			}
			if isRetryableTransition(err) && time.Now().Before(deadline) {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(500 * time.Millisecond):
				}
				continue
			}
			return fmt.Errorf("enable TTL on table %q: %w", d.table, err)
		}
		if err := d.waitTTL(ctx, deadline, types.TimeToLiveStatusEnabled, logTTLAttribute); err != nil {
			return err
		}
		return nil
	}
}

func (d *Dynamo) capabilityWait() time.Duration {
	if d.waitTimeout > time.Hour {
		return d.waitTimeout
	}
	return time.Hour
}

func (d *Dynamo) waitTTL(ctx context.Context, deadline time.Time, want types.TimeToLiveStatus, attr string) error {
	for {
		out, err := d.client.DescribeTimeToLive(ctx, &dynamodb.DescribeTimeToLiveInput{
			TableName: aws.String(d.table),
		})
		if err == nil && out.TimeToLiveDescription != nil &&
			out.TimeToLiveDescription.TimeToLiveStatus == want &&
			(attr == "" || aws.ToString(out.TimeToLiveDescription.AttributeName) == attr) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("TTL for table %q did not become %s in time", d.table, want)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
