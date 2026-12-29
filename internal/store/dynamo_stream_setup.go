package store

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// ensureStream enables DynamoDB Streams with NEW_AND_OLD_IMAGES when needed.
// DynamoDB forbids changing StreamViewType while a stream is enabled, so an
// existing stream with another view type is disabled first and re-enabled.
func (d *Dynamo) ensureStream(ctx context.Context) error {
	out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		return fmt.Errorf("describe table %q: %w", d.table, err)
	}
	spec := out.Table.StreamSpecification
	enabled := spec != nil && aws.ToBool(spec.StreamEnabled)
	correctView := spec != nil &&
		spec.StreamViewType == types.StreamViewTypeNewAndOldImages
	if enabled && !correctView {
		if _, err := d.client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
			TableName: aws.String(d.table),
			StreamSpecification: &types.StreamSpecification{
				StreamEnabled: aws.Bool(false),
			},
		}); err != nil {
			return fmt.Errorf("disable stream with wrong view type on table %q: %w", d.table, err)
		}
		if err := d.waitStreamDisabled(ctx); err != nil {
			return err
		}
		enabled = false
	}
	if !enabled {
		if _, err := d.client.UpdateTable(ctx, &dynamodb.UpdateTableInput{
			TableName: aws.String(d.table),
			StreamSpecification: &types.StreamSpecification{
				StreamEnabled:  aws.Bool(true),
				StreamViewType: types.StreamViewTypeNewAndOldImages,
			},
		}); err != nil {
			return fmt.Errorf("enable stream on table %q: %w", d.table, err)
		}
	}
	return d.waitStreamReady(ctx)
}

func streamDisabledAndTableActive(table *types.TableDescription) bool {
	if table == nil || table.TableStatus != types.TableStatusActive {
		return false
	}
	spec := table.StreamSpecification
	return spec == nil || !aws.ToBool(spec.StreamEnabled)
}

func streamReadyAndTableActive(table *types.TableDescription) bool {
	if table == nil || table.TableStatus != types.TableStatusActive {
		return false
	}
	spec := table.StreamSpecification
	return spec != nil && aws.ToBool(spec.StreamEnabled) &&
		spec.StreamViewType == types.StreamViewTypeNewAndOldImages &&
		aws.ToString(table.LatestStreamArn) != ""
}

func (d *Dynamo) waitStreamDisabled(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
			TableName: aws.String(d.table),
		})
		if err == nil && streamDisabledAndTableActive(out.Table) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stream for table %q did not become disabled in time", d.table)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (d *Dynamo) waitStreamReady(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	for {
		out, err := d.client.DescribeTable(ctx, &dynamodb.DescribeTableInput{
			TableName: aws.String(d.table),
		})
		if err == nil && streamReadyAndTableActive(out.Table) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("stream for table %q did not become ready in time", d.table)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
