// Package store persists PocketBase-style collections and records.
package store

import (
	"context"
	"errors"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrConflict      = errors.New("conflict")
	ErrInvalidCursor = errors.New("invalid cursor")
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

// RecordQuery describes a pushed-down record query. Mode, Field and bounds
// are translated from the filter/sort planner; Cursor resumes after a
// previously returned candidate.
type RecordQuery struct {
	CollectionID string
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

	CreateCollection(ctx context.Context, col map[string]any) error
	GetCollection(ctx context.Context, idOrName string) (map[string]any, error)
	PutCollection(ctx context.Context, col map[string]any, oldName string) error
	DeleteCollection(ctx context.Context, id, name string) error
	ListCollections(ctx context.Context) ([]map[string]any, error)

	GetRecord(ctx context.Context, collectionID, recordID string) (map[string]any, error)
	CreateRecord(ctx context.Context, collectionID string, rec map[string]any, indexFields []string) error
	PutRecord(ctx context.Context, collectionID string, oldRec, rec map[string]any, indexFields []string) error
	DeleteRecord(ctx context.Context, collectionID, recordID string, oldRec map[string]any, indexFields []string) error
	ListRecords(ctx context.Context, collectionID string) ([]map[string]any, error)
	DeleteRecords(ctx context.Context, collectionID string) error

	QueryRecords(ctx context.Context, q RecordQuery) (CandidateBatch, error)
	ValidateIndexes(ctx context.Context, collectionID string, indexFields []string) error
	RebuildIndexes(ctx context.Context, collectionID string, indexFields []string) (int, error)
}
