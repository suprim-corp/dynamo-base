package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	defaultLogPageLimit = 50
	maxLogPageLimit     = 200
	maxLogQuerySpan     = 90 * 24 * time.Hour
)

type LogQuery = store.LogQuery
type LogPage = store.LogPage
type BackupStatus = store.BackupStatus

// RecordLog stores a structured log entry when operational logging is enabled.
func (a *App) RecordLog(ctx context.Context, entry map[string]any) error {
	settings, err := a.GetSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Logs.Enabled {
		return nil
	}
	return a.writeLogEntry(ctx, entry, settings.Logs.RetentionDays)
}

func prepareLogEntry(entry map[string]any, retentionDays int) (map[string]any, time.Time, time.Time) {
	if retentionDays < 1 {
		retentionDays = defaultLogRetentionDays
	}
	now := time.Now().UTC()
	entry["id"] = newLogID()
	entry["created"] = now.Format(time.RFC3339Nano)
	if _, exists := entry["level"]; !exists {
		entry["level"] = "info"
	}
	expires := now.Add(time.Duration(retentionDays) * 24 * time.Hour)
	return entry, now, expires
}

func (a *App) writeLogEntry(ctx context.Context, entry map[string]any, retentionDays int) error {
	if a == nil || a.st == nil {
		return nil
	}
	entry, now, expires := prepareLogEntry(entry, retentionDays)
	return a.st.PutLog(ctx, entry, now, expires)
}

func newLogID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("log%d", time.Now().UTC().UnixNano())
	}
	return "log_" + hex.EncodeToString(buf[:])
}

// QueryLogs validates filters and returns a descending bounded log page.
func (a *App) QueryLogs(ctx context.Context, query LogQuery) (LogPage, error) {
	verr := newValidationError()
	if query.Level != "" {
		switch query.Level {
		case "debug", "info", "warn", "error":
		default:
			verr.add("level", "Must be one of debug, info, warn or error.")
		}
	}
	now := time.Now().UTC()
	if query.To.IsZero() {
		query.To = now
	}
	if query.From.IsZero() {
		query.From = query.To.Add(-7 * 24 * time.Hour)
	}
	if query.To.Before(query.From) {
		verr.add("to", "Must not be before from.")
	} else if query.To.Sub(query.From) > maxLogQuerySpan {
		verr.add("from", "Time range must not exceed 90 days.")
	}
	if query.Limit == 0 {
		query.Limit = defaultLogPageLimit
	}
	if query.Limit < 1 || query.Limit > maxLogPageLimit {
		verr.add("limit", fmt.Sprintf("Must be between 1 and %d.", maxLogPageLimit))
	}
	if !verr.empty() {
		return LogPage{}, verr
	}
	page, err := a.st.QueryLogs(ctx, query)
	if errors.Is(err, store.ErrInvalidCursor) {
		return LogPage{}, &ValidationError{Fields: map[string]string{"cursor": "Invalid cursor."}}
	}
	return page, err
}

// GetBackupStatus returns live DynamoDB PITR and on-demand backup metadata.
func (a *App) GetBackupStatus(ctx context.Context) (BackupStatus, error) {
	status, err := a.st.GetBackupStatus(ctx)
	if err != nil {
		return BackupStatus{}, err
	}
	if status.Backups == nil {
		status.Backups = []store.BackupSummary{}
	}
	return status, nil
}
