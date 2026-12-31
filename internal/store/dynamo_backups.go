package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const backupRestoreGuidance = "Restore a point-in-time copy or on-demand backup to a new DynamoDB table with AWS, validate it, then point DYNAMO_BASE_TABLE at the restored table. In-app restore is intentionally disabled."

func apiErrorCode(err error) string {
	var apiErr interface{ ErrorCode() string }
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode()
	}
	return ""
}

func isUnknownOperation(err error) bool {
	return err != nil && apiErrorCode(err) == "UnknownOperationException"
}

// ensurePITR enables point-in-time recovery on real DynamoDB endpoints.
// DynamoDB Local does not implement backup APIs and returns
// UnknownOperationException, which is treated as an unsupported capability.
func (d *Dynamo) ensurePITR(ctx context.Context) error {
	out, err := d.client.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		if isUnknownOperation(err) {
			return nil
		}
		return fmt.Errorf("describe continuous backups for table %q: %w", d.table, err)
	}
	if out.ContinuousBackupsDescription != nil &&
		out.ContinuousBackupsDescription.PointInTimeRecoveryDescription != nil &&
		out.ContinuousBackupsDescription.PointInTimeRecoveryDescription.PointInTimeRecoveryStatus == types.PointInTimeRecoveryStatusEnabled {
		return nil
	}
	_, err = d.client.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
		TableName: aws.String(d.table),
		PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
			PointInTimeRecoveryEnabled: aws.Bool(true),
		},
	})
	if err != nil {
		if isUnknownOperation(err) {
			return nil
		}
		return fmt.Errorf("enable point-in-time recovery on table %q: %w", d.table, err)
	}
	return nil
}

// GetBackupStatus returns live PITR and on-demand backup metadata from AWS.
func (d *Dynamo) GetBackupStatus(ctx context.Context) (BackupStatus, error) {
	status := BackupStatus{
		Table:           d.table,
		Backups:         []BackupSummary{},
		RestoreGuidance: backupRestoreGuidance,
	}
	desc, err := d.client.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		if isUnknownOperation(err) {
			status.Supported = false
			status.Message = "This DynamoDB endpoint does not implement backup and point-in-time-recovery metadata APIs."
			return status, nil
		}
		return BackupStatus{}, fmt.Errorf("describe continuous backups for table %q: %w", d.table, err)
	}
	status.Supported = true
	if desc.ContinuousBackupsDescription != nil &&
		desc.ContinuousBackupsDescription.PointInTimeRecoveryDescription != nil {
		pitr := desc.ContinuousBackupsDescription.PointInTimeRecoveryDescription
		status.PITRStatus = string(pitr.PointInTimeRecoveryStatus)
		status.PITREnabled = pitr.PointInTimeRecoveryStatus == types.PointInTimeRecoveryStatusEnabled
		status.EarliestRestorable = pitr.EarliestRestorableDateTime
		status.LatestRestorable = pitr.LatestRestorableDateTime
	}
	backups, err := d.client.ListBackups(ctx, &dynamodb.ListBackupsInput{
		TableName: aws.String(d.table),
	})
	if err != nil {
		if isUnknownOperation(err) {
			status.Supported = false
			status.Message = "This DynamoDB endpoint does not implement backup metadata APIs."
			return status, nil
		}
		return BackupStatus{}, fmt.Errorf("list backups for table %q: %w", d.table, err)
	}
	for _, b := range backups.BackupSummaries {
		item := BackupSummary{
			ARN:       aws.ToString(b.BackupArn),
			Name:      aws.ToString(b.BackupName),
			Status:    string(b.BackupStatus),
			Type:      string(b.BackupType),
			CreatedAt: aws.ToTime(b.BackupCreationDateTime).UTC(),
			SizeBytes: aws.ToInt64(b.BackupSizeBytes),
		}
		if b.BackupExpiryDateTime != nil {
			expires := b.BackupExpiryDateTime.UTC()
			item.ExpiresAt = &expires
		}
		status.Backups = append(status.Backups, item)
	}
	return status, nil
}
