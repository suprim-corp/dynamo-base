package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/filter"
)

// GetRecordRaw fetches a record without applying view rules.
func (a *App) GetRecordRaw(ctx context.Context, col map[string]any, id string) (map[string]any, error) {
	return a.st.GetRecord(ctx, collectionID(col), id)
}

// FileFieldForFilename returns the file field of rec that owns filename.
func (a *App) FileFieldForFilename(col, rec map[string]any, filename string) (FieldDef, bool) {
	if !isSafeStoredFilename(filename) {
		return FieldDef{}, false
	}
	for _, f := range collectionFields(col) {
		if f.Type != "file" {
			continue
		}
		for _, name := range fileValues(rec, f.Name) {
			if name == filename {
				return f, true
			}
		}
	}
	return FieldDef{}, false
}

// CanAccessFile checks the target collection's viewRule for protected file
// fields. Non-protected files follow PocketBase semantics and are publicly
// accessible by their generated URL.
func (a *App) CanAccessFile(ctx context.Context, col, rec map[string]any, field FieldDef, actor *Actor) (bool, error) {
	if !field.Protected {
		return true, nil
	}
	if actor.IsSuper() {
		return true, nil
	}
	rule := collectionRule(col, "viewRule")
	if rule == nil {
		return false, nil
	}
	if *rule == "" {
		return true, nil
	}
	fctx := a.ruleContext(ctx, col, rec, actor, nil, *rule)
	return filter.Match(*rule, fctx)
}

// OpenFile opens the object backing filename for the record.
func (a *App) OpenFile(ctx context.Context, col, rec map[string]any, filename string) (*blobstore.Object, error) {
	if a.blobs == nil {
		return nil, blobstore.ErrNotConfigured
	}
	if !isSafeStoredFilename(filename) {
		return nil, blobstore.ErrNotFound
	}
	obj, err := a.blobs.Open(ctx, fileObjectKey(collectionID(col), strVal(rec, "id"), filename))
	if errors.Is(err, blobstore.ErrNotFound) {
		return nil, blobstore.ErrNotFound
	}
	return obj, err
}
