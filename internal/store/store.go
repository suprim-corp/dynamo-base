// Package store persists PocketBase-style collections and records.
package store

import (
	"context"
	"errors"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// Store is the persistence contract consumed by the app layer. Collections
// and records are represented as JSON-shaped maps.
type Store interface {
	EnsureTable(ctx context.Context) error

	CreateCollection(ctx context.Context, col map[string]any) error
	GetCollection(ctx context.Context, idOrName string) (map[string]any, error)
	PutCollection(ctx context.Context, col map[string]any, oldName string) error
	DeleteCollection(ctx context.Context, id, name string) error
	ListCollections(ctx context.Context) ([]map[string]any, error)

	GetRecord(ctx context.Context, collectionID, recordID string) (map[string]any, error)
	CreateRecord(ctx context.Context, collectionID string, rec map[string]any) error
	PutRecord(ctx context.Context, collectionID string, rec map[string]any) error
	DeleteRecord(ctx context.Context, collectionID, recordID string) error
	ListRecords(ctx context.Context, collectionID string) ([]map[string]any, error)
	DeleteRecords(ctx context.Context, collectionID string) error
}
