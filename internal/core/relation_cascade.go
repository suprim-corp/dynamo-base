package core

import (
	"context"
)

type plannedCascadeRecord struct {
	colIdx       int
	id           string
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

// planCascade builds the full deletion graph level by level: level 0 are the
// requested target records, deeper levels are cascade-dependent records.
// Every referencing collection is scanned/queried once per cascade group.
func (a *App) planCascade(ctx context.Context, targetCol map[string]any, targetIDs map[string]bool) ([]map[string]any, map[int][]plannedCascadeRecord, int, error) {
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return nil, nil, 0, err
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
	visited := map[string]bool{}
	levels := map[int][]plannedCascadeRecord{}
	targetCid := collectionID(cols[targetIdx])
	for id := range targetIDs {
		visited[targetCid+"#"+id] = true
		levels[0] = append(levels[0], plannedCascadeRecord{colIdx: targetIdx, id: id, parentColIdx: -1})
	}
	queue := []cascadeWork{{colIdx: targetIdx, ids: targetIDs, depth: 0}}
	maxDepth := 0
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

// executeCascade plans and deletes target/cascade records deepest-first. If a
// delete fails, undeleted ancestors remain and a retry can recompute the
// remaining cascade work instead of orphaning descendants.
func (a *App) executeCascade(ctx context.Context, targetCol map[string]any, targetIDs map[string]bool) error {
	if len(targetIDs) == 0 {
		return nil
	}
	firstPass := true
	for {
		cols, levels, maxDepth, err := a.planCascade(ctx, targetCol, targetIDs)
		if err != nil {
			return err
		}
		if !firstPass && maxDepth == 0 {
			return nil
		}
		startDepth := 1
		if firstPass {
			startDepth = 0
		}
		for depth := maxDepth; depth >= startDepth; depth-- {
			for _, planned := range levels[depth] {
				var check func(map[string]any) bool
				if planned.parentColIdx >= 0 {
					parentCol := cols[planned.parentColIdx]
					fields := cascadeFieldsFor(cols[planned.colIdx], parentCol)
					parentIDs := planned.parentIDs
					check = func(rec map[string]any) bool {
						return cascadeMatchesAny(rec, fields, parentIDs)
					}
				}
				deleted, err := a.deleteStoredRecordChecked(ctx, &cols[planned.colIdx], planned.id, check)
				if err != nil {
					return err
				}
				if deleted == nil {
					continue
				}
				a.deleteRecordFiles(ctx, cols[planned.colIdx], deleted)
				if collectionIsAuth(cols[planned.colIdx]) {
					a.realtime.syncAuthRecord(cols[planned.colIdx], "delete", deleted)
				}
			}
		}
		firstPass = false
	}
}

// cascadeRelationDeletes deletes records whose cascadeDelete relation points
// at the deleted record, including self-referential relations.
func (a *App) cascadeRelationDeletes(ctx context.Context, targetCol map[string]any, targetRecID string, visited map[string]bool) error {
	key := collectionID(targetCol) + "#" + targetRecID
	if visited[key] {
		return nil
	}
	visited[key] = true
	return a.executeCascade(ctx, targetCol, map[string]bool{targetRecID: true})
}
