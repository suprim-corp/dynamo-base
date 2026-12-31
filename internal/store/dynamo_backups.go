package store

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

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

func isAccessDenied(err error) bool {
	code := apiErrorCode(err)
	switch code {
	case "AccessDeniedException", "AccessDenied", "UnauthorizedOperation":
		return true
	}
	return strings.HasPrefix(code, "AccessDenied")
}

func isRetryableTransition(err error) bool {
	switch apiErrorCode(err) {
	case "ResourceInUseException", "ThrottlingException", "RequestLimitExceeded",
		"ProvisionedThroughputExceededException", "TransactionConflictException":
		return true
	}
	return false
}

func isRetryablePITR(err error) bool {
	if isRetryableTransition(err) {
		return true
	}
	code := apiErrorCode(err)
	return code == "ValidationException" && strings.Contains(strings.ToLower(err.Error()), "point in time")
}

// ensurePITR enables point-in-time recovery on real DynamoDB endpoints. It
// retries transient post-create availability errors, tolerates concurrent
// starters and skips permission denials for read-only runtime roles.
func (d *Dynamo) ensurePITR(ctx context.Context) error {
	deadline := time.Now().Add(d.waitTimeout)
	for {
		out, err := d.client.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{
			TableName: aws.String(d.table),
		})
		if err != nil {
			switch {
			case isUnknownOperation(err):
				return nil
			case isAccessDenied(err):
				log.Printf("[store] skip PITR setup on table %q: %v", d.table, err)
				return nil
			case isRetryablePITR(err) && time.Now().Before(deadline):
				if !sleepTransition(ctx) {
					return ctx.Err()
				}
				continue
			}
			return fmt.Errorf("describe continuous backups for table %q: %w", d.table, err)
		}
		if pitrEnabled(out.ContinuousBackupsDescription) {
			return nil
		}
		_, err = d.client.UpdateContinuousBackups(ctx, &dynamodb.UpdateContinuousBackupsInput{
			TableName: aws.String(d.table),
			PointInTimeRecoverySpecification: &types.PointInTimeRecoverySpecification{
				PointInTimeRecoveryEnabled: aws.Bool(true),
			},
		})
		if err == nil {
			return nil
		}
		switch {
		case isUnknownOperation(err):
			return nil
		case isAccessDenied(err):
			log.Printf("[store] skip PITR setup on table %q: %v", d.table, err)
			return nil
		}
		if described, derr := d.client.DescribeContinuousBackups(ctx, &dynamodb.DescribeContinuousBackupsInput{TableName: aws.String(d.table)}); derr == nil &&
			pitrEnabled(described.ContinuousBackupsDescription) {
			return nil
		}
		if isRetryablePITR(err) && time.Now().Before(deadline) {
			if !sleepTransition(ctx) {
				return ctx.Err()
			}
			continue
		}
		return fmt.Errorf("enable point-in-time recovery on table %q: %w", d.table, err)
	}
}

func pitrEnabled(desc *types.ContinuousBackupsDescription) bool {
	return desc != nil && desc.PointInTimeRecoveryDescription != nil &&
		desc.PointInTimeRecoveryDescription.PointInTimeRecoveryStatus == types.PointInTimeRecoveryStatusEnabled
}

func sleepTransition(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(500 * time.Millisecond):
		return true
	}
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
	if desc.ContinuousBackupsDescription == nil ||
		desc.ContinuousBackupsDescription.PointInTimeRecoveryDescription == nil {
		status.Supported = false
		status.PITRStatus = "UNKNOWN"
		status.Message = "Point-in-time recovery metadata is unavailable for this table."
		return status, nil
	}
	pitr := desc.ContinuousBackupsDescription.PointInTimeRecoveryDescription
	status.PITRStatus = string(pitr.PointInTimeRecoveryStatus)
	status.PITREnabled = pitr.PointInTimeRecoveryStatus == types.PointInTimeRecoveryStatusEnabled
	status.EarliestRestorable = pitr.EarliestRestorableDateTime
	status.LatestRestorable = pitr.LatestRestorableDateTime

	var start *string
	for {
		backups, err := d.client.ListBackups(ctx, &dynamodb.ListBackupsInput{
			TableName:               aws.String(d.table),
			ExclusiveStartBackupArn: start,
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
		next := aws.ToString(backups.LastEvaluatedBackupArn)
		if next == "" || (start != nil && *start == next) {
			break
		}
		start = aws.String(next)
	}
	return status, nil
}
