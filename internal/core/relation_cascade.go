package core

import (
	"context"
)

type plannedCascadeRecord struct {
	colIdx       int
	id           string
	depth        int
	parentColIdx int
	parentIDs    map[string]bool
}

type cascadeWork struct {
	colIdx int
	ids    map[string]bool
	depth  int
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

func cascadeMatchedParentIDs(rec map[string]any, fields []FieldDef, parentIDs map[string]bool) map[string]bool {
	var out map[string]bool
	for _, f := range fields {
		for _, id := range relationIDs(rec, f.Name) {
			if parentIDs[id] {
				if out == nil {
					out = map[string]bool{}
				}
				out[id] = true
			}
		}
	}
	return out
}

func cascadeMatchesAny(rec map[string]any, fields []FieldDef, targetIDs map[string]bool) bool {
	return len(cascadeMatchedParentIDs(rec, fields, targetIDs)) > 0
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

func (a *App) cascadeRecordsFor(ctx context.Context, col map[string]any, fields []FieldDef, targetIDs map[string]bool) ([]map[string]any, error) {
	if len(targetIDs) == 1 && cascadeFieldsIndexed(col, fields) {
		id := ""
		for value := range targetIDs {
			id = value
		}
		return a.cascadeCandidates(ctx, col, fields, id)
	}
	return a.st.ListRecordsConsistent(ctx, collectionID(col))
}

// planCascadeFromRoots builds the full deletion graph level by level: roots
// are records already being deleted (or considered deleted for replans); each
// deeper level contains current records transitively referencing a level.
// Every referencing collection is scanned/queried once per cascade group.
func (a *App) planCascadeFromRoots(ctx context.Context, rootGroups map[string]map[string]bool, includeRootDeletion bool) ([]map[string]any, map[int][]plannedCascadeRecord, int, error) {
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	byID := make(map[string]int, len(cols))
	for i := range cols {
		byID[collectionID(cols[i])] = i
	}
	visited := map[string]bool{}
	levels := map[int][]plannedCascadeRecord{}
	queue := make([]cascadeWork, 0, len(rootGroups))
	maxDepth := 0
	for colID, ids := range rootGroups {
		if len(ids) == 0 {
			continue
		}
		idx, ok := byID[colID]
		if !ok {
			continue
		}
		for id := range ids {
			visited[colID+"#"+id] = true
			if includeRootDeletion {
				levels[0] = append(levels[0], plannedCascadeRecord{
					colIdx: idx, id: id, depth: 0, parentColIdx: -1,
				})
			}
		}
		queue = append(queue, cascadeWork{colIdx: idx, ids: ids, depth: 0})
	}
	for len(queue) > 0 {
		work := queue[0]
		queue = queue[1:]
		target := cols[work.colIdx]
		for j := range cols {
			cascadeFields := cascadeFieldsFor(cols[j], target)
			if len(cascadeFields) == 0 {
				continue
			}
			candidates, err := a.cascadeRecordsFor(ctx, cols[j], cascadeFields, work.ids)
			if err != nil {
				return nil, nil, 0, err
			}
			var next map[string]bool
			for _, candidate := range candidates {
				recID := strVal(candidate, "id")
				if recID == "" {
					continue
				}
				key := collectionID(cols[j]) + "#" + recID
				if visited[key] || !cascadeMatchesAny(candidate, cascadeFields, work.ids) {
					continue
				}
				visited[key] = true
				depth := work.depth + 1
				levels[depth] = append(levels[depth], plannedCascadeRecord{
					colIdx:       j,
					id:           recID,
					depth:        depth,
					parentColIdx: work.colIdx,
					parentIDs:    work.ids,
				})
				if depth > maxDepth {
					maxDepth = depth
				}
				if next == nil {
					next = map[string]bool{}
				}
				next[recID] = true
			}
			if len(next) > 0 {
				queue = append(queue, cascadeWork{colIdx: j, ids: next, depth: work.depth + 1})
			}
		}
	}
	return cols, levels, maxDepth, nil
}
