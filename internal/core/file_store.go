package core

import (
	"context"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
)

func collectionFilesPrefix(collectionID string) string {
	return "collections/" + collectionID + "/"
}

func fileObjectKey(collectionID, recordID, filename string) string {
	return collectionFilesPrefix(collectionID) + recordID + "/" + filename
}

func collectionHasFileFields(col map[string]any) bool {
	for _, f := range collectionFields(col) {
		if f.Type == "file" {
			return true
		}
	}
	return false
}

func (a *App) uploadPreparedFiles(ctx context.Context, cid, rid string, pending []pendingFile) ([]string, error) {
	if len(pending) == 0 {
		return nil, nil
	}
	if a.blobs == nil {
		return nil, blobstore.ErrNotConfigured
	}
	keys := make([]string, 0, len(pending))
	for _, file := range pending {
		key := fileObjectKey(cid, rid, file.StoredName)
		if err := a.blobs.Put(ctx, key, file.Data, file.ContentType); err != nil {
			a.deleteObjectKeys(ctx, keys)
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (a *App) deleteObjectKeys(ctx context.Context, keys []string) {
	if a.blobs == nil {
		return
	}
	for _, key := range keys {
		_ = a.blobs.Delete(ctx, key)
	}
}

func (a *App) deleteRecordFiles(ctx context.Context, col, rec map[string]any) {
	if a.blobs == nil || !collectionHasFileFields(col) {
		return
	}
	cid := collectionID(col)
	rid := strVal(rec, "id")
	if cid == "" || rid == "" {
		return
	}
	keys := make([]string, 0)
	for _, f := range collectionFields(col) {
		if f.Type != "file" {
			continue
		}
		for _, name := range fileValues(rec, f.Name) {
			if !isSafeStoredFilename(name) {
				continue
			}
			keys = append(keys, fileObjectKey(cid, rid, name))
		}
	}
	a.deleteObjectKeys(ctx, keys)
}

func (a *App) deleteReplacedFiles(ctx context.Context, col map[string]any, rid string, oldNames, newNames map[string][]string) {
	if a.blobs == nil || !collectionHasFileFields(col) {
		return
	}
	cid := collectionID(col)
	keys := make([]string, 0)
	for fieldName, old := range oldNames {
		keep := fileNameSet(newNames[fieldName])
		for _, name := range old {
			if keep[name] || !isSafeStoredFilename(name) {
				continue
			}
			keys = append(keys, fileObjectKey(cid, rid, name))
		}
	}
	a.deleteObjectKeys(ctx, keys)
}
