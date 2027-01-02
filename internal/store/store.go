// Package store persists PocketBase-style collections and records.
package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrConflict          = errors.New("conflict")
	ErrMigrationNotFound = ErrNotFound
	ErrMigrationConflict = ErrConflict
	ErrInvalidCursor     = errors.New("invalid cursor")
	ErrIndexStateChanged = errors.New("collection index state changed")
	ErrRecordModified    = errors.New("record modified concurrently")
)

// QueryMode selects how QueryRecords reads candidate records.
type QueryMode string

const (
	// QueryAll reads records via the collection GSI in created order.
	QueryAll QueryMode = ""
	// QueryEq reads the eq index partition for an indexed field value.
	QueryEq QueryMode = "eq"
	// QueryRange reads the sort index partition for an indexed field,
	// optionally restricted by equality or range bounds.
	QueryRange QueryMode = "range"
)

// Bound is one inclusive or exclusive range bound on an indexed field.
type Bound struct {
	Value     any
	Inclusive bool
}

// IndexField describes one declared index and the field type that determines
// how record values are encoded into index keys.
type IndexField struct {
	Name string
	Type string
	// Multi is true for a multi-value relation. Each relation id gets its
	// own equality and sort index entries.
	Multi bool
}

// RecordIndex is the target index generation and field set for record writes.
// Generation isolates rebuilds from live queries: writes during a rebuild are
// routed to the generation being built.
type RecordIndex struct {
	Generation string
	Fields     []IndexField
	// ActiveGen and BuildGen describe the collection index state the write
	// was planned against. When ActiveGen is set, record transactions include
	// a ConditionCheck on the collection item so a concurrent schema change or
	// rebuild switch aborts the write instead of adding entries to a stale
	// generation.
	ActiveGen string
	BuildGen  string
}

// RecordQuery describes a pushed-down record query. Mode, Field and bounds
// are translated from the filter/sort planner; Cursor resumes after a
// previously returned candidate.
type RecordQuery struct {
	CollectionID string
	IndexGen     string
	Mode         QueryMode
	Field        string
	EqValue      any
	Lower        *Bound
	Upper        *Bound
	Ascending    bool
	Cursor       string
}

// QueryCandidate is a record returned by QueryRecords with the cursor that
// resumes scanning immediately after this record.
type QueryCandidate struct {
	Record map[string]any
	Cursor string
}

// CandidateBatch is one batch of candidate records.
type CandidateBatch struct {
	Items []QueryCandidate
	// NextCursor resumes after the last item of the batch and is empty when
	// the query is exhausted.
	NextCursor string
}

// Store is the persistence contract consumed by the app layer. Collections
// and records are represented as JSON-shaped maps. Index field names are
// passed by the app layer based on the collection schema.
type Store interface {
	EnsureTable(ctx context.Context) error

	GetSettings(ctx context.Context) (map[string]any, error)
	GetSettingsWithRev(ctx context.Context) (map[string]any, string, error)
	PutSettings(ctx context.Context, settings map[string]any) error
	PutSettingsWithLog(ctx context.Context, settings, entry map[string]any, created, expires time.Time, expectedRev string) error
	PutLog(ctx context.Context, entry map[string]any, created, expires time.Time) error
	QueryLogs(ctx context.Context, query LogQuery) (LogPage, error)
	GetBackupStatus(ctx context.Context) (BackupStatus, error)

	CreateCollection(ctx context.Context, col map[string]any) error
	GetCollection(ctx context.Context, idOrName string) (map[string]any, error)
	PutCollection(ctx context.Context, col map[string]any, oldName string) error
	DeleteCollection(ctx context.Context, id, name string) error
	ListCollections(ctx context.Context) ([]map[string]any, error)

	GetRecord(ctx context.Context, collectionID, recordID string) (map[string]any, error)
	GetRecordWithRev(ctx context.Context, collectionID, recordID string) (map[string]any, string, error)
	GetRecords(ctx context.Context, collectionID string, ids []string) (map[string]map[string]any, error)
	CreateRecord(ctx context.Context, collectionID string, rec map[string]any, index RecordIndex) error
	PutRecord(ctx context.Context, collectionID string, oldRec, rec map[string]any, index RecordIndex) error
	PutRecordIfRev(ctx context.Context, collectionID string, oldRec, rec map[string]any, index RecordIndex, expectedRev string) error
	DeleteRecord(ctx context.Context, collectionID, recordID string, oldRec map[string]any, index RecordIndex) error
	DeleteRecordIfRev(ctx context.Context, collectionID, recordID string, oldRec map[string]any, index RecordIndex, expectedRev string) error
	ListRecords(ctx context.Context, collectionID string) ([]map[string]any, error)
	ListRecordsConsistent(ctx context.Context, collectionID string) ([]map[string]any, error)
	DeleteRecords(ctx context.Context, collectionID string) error
	CommitRecordWrites(ctx context.Context, writes []RecordWrite) error

	PutAuthToken(ctx context.Context, collectionID, recordID, tokenType string, token map[string]any) error

	GetOAuth2Link(ctx context.Context, collectionID, provider, providerUserID string) (map[string]any, error)
	PutOAuth2LinkIfAbsent(ctx context.Context, collectionID, provider, providerUserID, recordID string) error
	DeleteOAuth2Link(ctx context.Context, collectionID, provider, providerUserID string) error
	DeleteOAuth2LinksForRecord(ctx context.Context, collectionID, recordID string) error
	DeleteOAuth2LinksForCollection(ctx context.Context, collectionID string) error
	PutAuthTokenIfAbsent(ctx context.Context, collectionID, recordID, tokenType string, token map[string]any) error
	PutAuthTokenIfEtag(ctx context.Context, collectionID, recordID, tokenType, expectedEtag string, token map[string]any) error
	GetAuthToken(ctx context.Context, collectionID, recordID, tokenType string) (map[string]any, error)
	ConsumeAuthToken(ctx context.Context, collectionID, recordID, tokenType, tokenHash string) (map[string]any, error)
	DeleteAuthToken(ctx context.Context, collectionID, recordID, tokenType string) error

	QueryRecords(ctx context.Context, q RecordQuery) (CandidateBatch, error)
	ValidateIndexes(ctx context.Context, collectionID string, fields []IndexField) error
	RebuildIndexes(ctx context.Context, collectionID, generation string, fields []IndexField) (int, error)
	DeleteIndexGenerationsExcept(ctx context.Context, collectionID, keepGeneration string) error

	ListMigrationMetadata(ctx context.Context) ([]MigrationMetadata, error)
	GetMigrationMetadata(ctx context.Context, version int64) (MigrationMetadata, error)
	PutMigrationStatus(ctx context.Context, metadata MigrationMetadata, expectedStatus string) error
	AcquireMigrationLock(ctx context.Context, operation string, version int64, hostname string, lease time.Duration) (MigrationLock, error)
	RenewMigrationLock(ctx context.Context, owner string, lease time.Duration) error
	ReleaseMigrationLock(ctx context.Context, owner string) error
	GetMigrationLock(ctx context.Context) (MigrationLock, error)
}

// LogQuery selects structured operational log entries.
type LogQuery struct {
	From   time.Time
	To     time.Time
	Level  string
	Limit  int
	Cursor string
}

// LogPage is one bounded page of descending log entries.
type LogPage struct {
	Items      []map[string]any `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

// BackupSummary describes one on-demand DynamoDB backup.
type BackupSummary struct {
	ARN       string     `json:"arn"`
	Name      string     `json:"name"`
	Status    string     `json:"status"`
	Type      string     `json:"type"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	SizeBytes int64      `json:"sizeBytes"`
}

// BackupStatus is live point-in-time recovery and on-demand backup metadata.
type BackupStatus struct {
	Table              string          `json:"table"`
	Supported          bool            `json:"supported"`
	Message            string          `json:"message,omitempty"`
	PITREnabled        bool            `json:"pitrEnabled"`
	PITRStatus         string          `json:"pitrStatus,omitempty"`
	EarliestRestorable *time.Time      `json:"earliestRestorableTime,omitempty"`
	LatestRestorable   *time.Time      `json:"latestRestorableTime,omitempty"`
	Backups            []BackupSummary `json:"backups"`
	RestoreGuidance    string          `json:"restoreGuidance"`
}
