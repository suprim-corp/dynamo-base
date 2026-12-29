package blobstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sort"
	"strings"
	"sync"
)

type memoryBlob struct {
	data        []byte
	contentType string
	etag        string
}

// Memory is a concurrency-safe in-memory Store used by tests and local tools.
type Memory struct {
	mu    sync.RWMutex
	blobs map[string]memoryBlob
}

// NewMemory creates an empty in-memory blob store.
func NewMemory() *Memory {
	return &Memory{blobs: map[string]memoryBlob{}}
}

func (m *Memory) Put(_ context.Context, key string, data []byte, contentType string) error {
	copied := append([]byte(nil), data...)
	sum := sha256.Sum256(copied)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobs[key] = memoryBlob{
		data:        copied,
		contentType: contentType,
		etag:        hex.EncodeToString(sum[:]),
	}
	return nil
}

func (m *Memory) Open(_ context.Context, key string) (*Object, error) {
	m.mu.RLock()
	blob, ok := m.blobs[key]
	m.mu.RUnlock()
	if !ok {
		return nil, ErrNotFound
	}
	return &Object{
		Body:        io.NopCloser(bytes.NewReader(blob.data)),
		Size:        int64(len(blob.data)),
		ContentType: blob.contentType,
		ETag:        blob.etag,
	}, nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blobs, key)
	return nil
}

func (m *Memory) DeletePrefix(_ context.Context, prefix string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.blobs {
		if strings.HasPrefix(key, prefix) {
			delete(m.blobs, key)
		}
	}
	return nil
}

// Len returns the number of stored objects.
func (m *Memory) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.blobs)
}

// Keys returns stored object keys sorted for deterministic assertions.
func (m *Memory) Keys() []string {
	m.mu.RLock()
	out := make([]string, 0, len(m.blobs))
	for key := range m.blobs {
		out = append(out, key)
	}
	m.mu.RUnlock()
	sort.Strings(out)
	return out
}
