package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// validateRelationValues checks that every referenced relation id exists in
// its target collection.
func (a *App) validateRelationValues(ctx context.Context, col, rec map[string]any) error {
	verr := newValidationError()
	for _, f := range collectionFields(col) {
		if f.Type != "relation" {
			continue
		}
		ids := relationIDs(rec, f.Name)
		if len(ids) == 0 {
			continue
		}
		target, err := a.st.GetCollection(ctx, f.CollectionID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				verr.add(f.Name, "Relation target collection was not found.")
				continue
			}
			return err
		}
		found, err := a.st.GetRecords(ctx, collectionID(target), ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if _, ok := found[id]; !ok {
				verr.add(f.Name, "Relation record was not found.")
				break
			}
		}
	}
	if !verr.empty() {
		return verr
	}
	return nil
}

// cascadeRelationDeletes deletes records in other collections whose
// cascadeDelete relation points at the deleted record.
func (a *App) cascadeRelationDeletes(ctx context.Context, targetColID, targetRecID string, visited map[string]bool) error {
	key := targetColID + "#" + targetRecID
	if visited[key] {
		return nil
	}
	visited[key] = true

	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return err
	}
	for _, col := range cols {
		if collectionID(col) == targetColID {
			continue
		}
		cascadeFields := make([]FieldDef, 0)
		for _, f := range collectionFields(col) {
			if f.Type == "relation" && f.CascadeDelete && f.CollectionID == targetColID {
				cascadeFields = append(cascadeFields, f)
			}
		}
		if len(cascadeFields) == 0 {
			continue
		}
		records, err := a.st.ListRecords(ctx, collectionID(col))
		if err != nil {
			return err
		}
		for _, rec := range records {
			matches := false
			for _, f := range cascadeFields {
				for _, id := range relationIDs(rec, f.Name) {
					if id == targetRecID {
						matches = true
						break
					}
				}
				if matches {
					break
				}
			}
			if !matches {
				continue
			}
			if err := a.st.DeleteRecord(ctx, collectionID(col), strVal(rec, "id"), rec, recordIndexState(col)); err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
				continue
			}
			if collectionIsAuth(col) {
				a.realtime.syncAuthRecord(col, "delete", rec)
			}
			if err := a.cascadeRelationDeletes(ctx, collectionID(col), strVal(rec, "id"), visited); err != nil {
				return err
			}
		}
	}
	return nil
}
