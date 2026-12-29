package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

type cascadeGroup struct {
	colIdx int
	ids    map[string]bool
}

func cascadeFieldsFor(col, targetCol map[string]any) []FieldDef {
	var out []FieldDef
	for _, f := range collectionFields(col) {
		if f.CascadeDelete && relationTargetsCollection(f, targetCol) {
			out = append(out, f)
		}
	}
	return out
}

func cascadeMatchesAny(rec map[string]any, fields []FieldDef, targetIDs map[string]bool) bool {
	for _, f := range fields {
		for _, id := range relationIDs(rec, f.Name) {
			if targetIDs[id] {
				return true
			}
		}
	}
	return false
}

func cascadeFieldsIndexed(col map[string]any, fields []FieldDef) bool {
	if !indexesReady(col) {
		return false
	}
	for _, f := range fields {
		if !f.Indexed || f.MaxSelect > 1 || !isStringIndexType(f.Type) {
			return false
		}
	}
	return true
}

// cascadeDeletedRecords resolves cascade-delete targets for one or more
// deleted records of the same collection. It loads referencing collections
// once per cascade group, so truncating many records does not rescan every
// referencing collection per record.
func (a *App) cascadeDeletedRecords(ctx context.Context, targetCol map[string]any, targetIDs map[string]bool, visited map[string]bool) error {
	if len(targetIDs) == 0 {
		return nil
	}
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return err
	}
	targetIdx := -1
	for i := range cols {
		if collectionID(cols[i]) == collectionID(targetCol) {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		cols = append(cols, targetCol)
		targetIdx = len(cols) - 1
	}
	targetKeyPrefix := collectionID(cols[targetIdx]) + "#"
	for id := range targetIDs {
		visited[targetKeyPrefix+id] = true
	}
	queue := []cascadeGroup{{colIdx: targetIdx, ids: targetIDs}}
	for len(queue) > 0 {
		group := queue[0]
		queue = queue[1:]
		target := cols[group.colIdx]
		for j := range cols {
			cascadeFields := cascadeFieldsFor(cols[j], target)
			if len(cascadeFields) == 0 {
				continue
			}
			var candidates []map[string]any
			if len(group.ids) == 1 && cascadeFieldsIndexed(cols[j], cascadeFields) {
				id := ""
				for value := range group.ids {
					id = value
				}
				candidates, err = a.cascadeCandidates(ctx, cols[j], cascadeFields, id)
			} else {
				candidates, err = a.st.ListRecordsConsistent(ctx, collectionID(cols[j]))
			}
			if err != nil {
				return err
			}
			var next map[string]bool
			for _, candidate := range candidates {
				recID := strVal(candidate, "id")
				if recID == "" {
					continue
				}
				key := collectionID(cols[j]) + "#" + recID
				if visited[key] || !cascadeMatchesAny(candidate, cascadeFields, group.ids) {
					continue
				}
				visited[key] = true
				deleted, err := a.deleteStoredRecord(ctx, &cols[j], recID)
				if err != nil {
					return err
				}
				if deleted == nil {
					continue
				}
				a.deleteRecordFiles(ctx, cols[j], deleted)
				if collectionIsAuth(cols[j]) {
					a.realtime.syncAuthRecord(cols[j], "delete", deleted)
				}
				if next == nil {
					next = map[string]bool{}
				}
				next[recID] = true
			}
			if len(next) > 0 {
				queue = append(queue, cascadeGroup{colIdx: j, ids: next})
			}
		}
	}
	return nil
}

// cascadeRelationDeletes deletes records whose cascadeDelete relation points
// at the deleted record, including self-referential relations.
func (a *App) cascadeRelationDeletes(ctx context.Context, targetCol map[string]any, targetRecID string, visited map[string]bool) error {
	key := collectionID(targetCol) + "#" + targetRecID
	if visited[key] {
		return nil
	}
	visited[key] = true
	err := a.cascadeDeletedRecords(ctx, targetCol, map[string]bool{targetRecID: true}, visited)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}
