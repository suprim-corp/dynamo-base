// Package blobstore stores record file binaries outside DynamoDB.
package blobstore

import (
	"context"
	"errors"
	"io"
)

var (
	// ErrNotFound is returned when a requested object does not exist.
	ErrNotFound = errors.New("blob not found")
	// ErrNotConfigured is returned when no blob store is configured.
	ErrNotConfigured = errors.New("blob storage is not configured")
)

// Object is an opened blob stream with its stored metadata.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
	ETag        string
}

// Store is the blob persistence contract used by file fields.
type Store interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Open(ctx context.Context, key string) (*Object, error)
	Delete(ctx context.Context, key string) error
	DeletePrefix(ctx context.Context, prefix string) error
}
