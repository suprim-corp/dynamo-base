package blobstore

import (
	"context"
	"errors"
	"io"
	"testing"
)

func TestMemoryBlobStoreLifecycle(t *testing.T) {
	ctx := context.Background()
	store := NewMemory()
	if err := store.Put(ctx, "a/b.txt", []byte("hello"), "text/plain"); err != nil {
		t.Fatal(err)
	}
	obj, err := store.Open(ctx, "a/b.txt")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(obj.Body)
	_ = obj.Body.Close()
	if err != nil || string(data) != "hello" || obj.Size != 5 || obj.ContentType != "text/plain" {
		t.Fatalf("open object data=%q size=%d type=%q err=%v", data, obj.Size, obj.ContentType, err)
	}
	if obj.ETag == "" || store.Len() != 1 || store.Keys()[0] != "a/b.txt" {
		t.Fatalf("object metadata/len/keys mismatch")
	}
	if err := store.Delete(ctx, "a/b.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, "a/b.txt"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("open deleted = %v, want ErrNotFound", err)
	}
	if store.Len() != 0 {
		t.Fatalf("len after delete = %d", store.Len())
	}
	_ = store.Put(ctx, "p/one", []byte("1"), "text/plain")
	_ = store.Put(ctx, "p/two", []byte("2"), "text/plain")
	_ = store.Put(ctx, "other/three", []byte("3"), "text/plain")
	if err := store.DeletePrefix(ctx, "p/"); err != nil {
		t.Fatal(err)
	}
	if store.Len() != 1 || store.Keys()[0] != "other/three" {
		t.Fatalf("delete prefix left keys %v", store.Keys())
	}
}

func TestNewS3RequiresBucket(t *testing.T) {
	if _, err := NewS3(context.Background(), S3Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty bucket err = %v, want ErrNotConfigured", err)
	}
}
