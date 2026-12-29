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

func relationTargetsCollection(f FieldDef, targetCol map[string]any) bool {
	return f.Type == "relation" &&
		(f.CollectionID == collectionID(targetCol) || f.CollectionID == collectionName(targetCol))
}

// cascadeRelationDeletes deletes records whose cascadeDelete relation points
// at the deleted record, including self-referential relations.
func (a *App) cascadeRelationDeletes(ctx context.Context, targetCol map[string]any, targetRecID string, visited map[string]bool) error {
	key := collectionID(targetCol) + "#" + targetRecID
	if visited[key] {
		return nil
	}
	visited[key] = true

	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return err
	}
	for _, col := range cols {
		cascadeFields := make([]FieldDef, 0)
		for _, f := range collectionFields(col) {
			if f.CascadeDelete && relationTargetsCollection(f, targetCol) {
				cascadeFields = append(cascadeFields, f)
			}
		}
		if len(cascadeFields) == 0 {
			continue
		}
		records, err := a.cascadeCandidates(ctx, col, cascadeFields, targetRecID)
		if err != nil {
			return err
		}
		for _, rec := range records {
			if collectionID(col) == collectionID(targetCol) && strVal(rec, "id") == targetRecID {
				continue
			}
			if !cascadeMatches(rec, cascadeFields, targetRecID) {
				continue
			}
			if err := a.st.DeleteRecord(ctx, collectionID(col), strVal(rec, "id"), rec, recordIndexState(col)); err != nil {
				if !errors.Is(err, store.ErrNotFound) {
					return err
				}
				continue
			}
			a.deleteRecordFiles(ctx, col, rec)
			if collectionIsAuth(col) {
				a.realtime.syncAuthRecord(col, "delete", rec)
			}
			if err := a.cascadeRelationDeletes(ctx, col, strVal(rec, "id"), visited); err != nil {
				return err
			}
		}
	}
	return nil
}

func cascadeMatches(rec map[string]any, fields []FieldDef, targetRecID string) bool {
	for _, f := range fields {
		for _, id := range relationIDs(rec, f.Name) {
			if id == targetRecID {
				return true
			}
		}
	}
	return false
}

// cascadeCandidates narrows cascade targets using an indexed single relation
// when every cascade field is indexed; otherwise it scans the collection.
func (a *App) cascadeCandidates(ctx context.Context, col map[string]any, fields []FieldDef, targetID string) ([]map[string]any, error) {
	useIndex := indexesReady(col)
	for _, f := range fields {
		if !f.Indexed || f.MaxSelect > 1 || !isStringIndexType(f.Type) {
			useIndex = false
			break
		}
	}
	if !useIndex {
		return a.st.ListRecords(ctx, collectionID(col))
	}
	seen := map[string]bool{}
	out := make([]map[string]any, 0)
	for _, f := range fields {
		qr := store.RecordQuery{
			CollectionID: collectionID(col),
			IndexGen:     strVal(col, "indexGen"),
			Mode:         store.QueryEq,
			Field:        f.Name,
			EqValue:      targetID,
			Ascending:    true,
		}
		for {
			batch, err := a.st.QueryRecords(ctx, qr)
			if err != nil {
				return nil, err
			}
			for _, cand := range batch.Items {
				id := strVal(cand.Record, "id")
				if !seen[id] {
					seen[id] = true
					out = append(out, cand.Record)
				}
			}
			if batch.NextCursor == "" {
				break
			}
			qr.Cursor = batch.NextCursor
		}
	}
	return out, nil
}
