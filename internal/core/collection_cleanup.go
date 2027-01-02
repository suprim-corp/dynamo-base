package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func removedFileFieldNames(oldCol, newCol map[string]any) []string {
	newTypes := map[string]string{}
	for _, f := range collectionFields(newCol) {
		newTypes[f.Name] = f.Type
	}
	var removed []string
	for _, f := range collectionFields(oldCol) {
		if f.Type != "file" {
			continue
		}
		if newTypes[f.Name] != "file" {
			removed = append(removed, f.Name)
		}
	}
	return removed
}

func (a *App) cleanupRemovedFileFields(ctx context.Context, cid string, removed []string) {
	if a.blobs == nil || len(removed) == 0 {
		return
	}
	records, err := a.st.ListRecordsConsistent(ctx, cid)
	if err != nil {
		return
	}
	for _, rec := range records {
		rid := strVal(rec, "id")
		if rid == "" {
			continue
		}
		for _, fieldName := range removed {
			for _, name := range fileValues(rec, fieldName) {
				if !isSafeStoredFilename(name) {
					continue
				}
				a.deleteObjectKeys(ctx, []string{fileObjectKey(cid, rid, name)})
			}
		}
	}
}

// deleteStoredRecord fetches the latest record revision, deletes it
// conditionally and retries when another writer wins or index state changes.
// A nil record without error means the record no longer exists or check
// rejected deleting the latest revision.
func (a *App) deleteStoredRecord(ctx context.Context, col *map[string]any, id string) (map[string]any, error) {
	return a.deleteStoredRecordChecked(ctx, col, id, nil)
}

func (a *App) deleteStoredRecordChecked(ctx context.Context, col *map[string]any, id string, check func(map[string]any) (bool, error)) (map[string]any, error) {
	cid := collectionID(*col)
	for attempt := 0; ; attempt++ {
		rec, rev, err := a.st.GetRecordWithRev(ctx, cid, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if check != nil {
			ok, err := check(rec)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, nil
			}
		}
		err = a.st.DeleteRecordIfRev(ctx, cid, id, rec, recordIndexState(*col), rev)
		switch {
		case err == nil:
			a.deleteAuthTokensForRecord(ctx, *col, id)
			_ = a.st.DeleteOAuth2LinksForRecord(ctx, collectionID(*col), id)
			if a.batch == nil {
				a.runPostHooks(ctx, RecordDelete, *col, rec, rec, nil)
			}
			return rec, nil
		case errors.Is(err, store.ErrRecordModified) && attempt < maxRecordWriteRetries:
			continue
		case errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries:
			refreshed, refreshErr := a.st.GetCollection(ctx, cid)
			if refreshErr != nil {
				return nil, refreshErr
			}
			*col = refreshed
			continue
		default:
			return nil, err
		}
	}
}
