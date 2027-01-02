package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) validateCascadePlan(ctx context.Context, cols []map[string]any, levels map[int][]plannedCascadeRecord, maxDepth int) (map[string]bool, error) {
	valid := map[string]bool{}
	for depth := 1; depth <= maxDepth; depth++ {
		for _, planned := range levels[depth] {
			cid := collectionID(cols[planned.colIdx])
			rec, err := a.st.GetRecord(ctx, cid, planned.id)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			parentCol := cols[planned.parentColIdx]
			fields := cascadeFieldsFor(cols[planned.colIdx], parentCol)
			matched := cascadeMatchedParentIDs(rec, fields, planned.parentIDs)
			if len(matched) == 0 {
				continue
			}
			key := cid + "#" + planned.id
			if planned.depth == 1 {
				valid[key] = true
				continue
			}
			parentPrefix := collectionID(parentCol) + "#"
			for parentID := range matched {
				if valid[parentPrefix+parentID] {
					valid[key] = true
					break
				}
			}
		}
	}
	return valid, nil
}

func (a *App) validatePlannedChain(ctx context.Context, cols []map[string]any, plannedByKey map[string]plannedCascadeRecord, planned plannedCascadeRecord, rec map[string]any) (bool, error) {
	parentCol := cols[planned.parentColIdx]
	fields := cascadeFieldsFor(cols[planned.colIdx], parentCol)
	matched := cascadeMatchedParentIDs(rec, fields, planned.parentIDs)
	if len(matched) == 0 {
		return false, nil
	}
	if planned.depth == 1 {
		return true, nil
	}
	for parentID := range matched {
		parentKey := collectionID(parentCol) + "#" + parentID
		parentPlan, ok := plannedByKey[parentKey]
		if !ok {
			continue
		}
		parentRec, err := a.st.GetRecord(ctx, collectionID(cols[parentPlan.colIdx]), parentID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return false, err
		}
		ok, err = a.validatePlannedChain(ctx, cols, plannedByKey, parentPlan, parentRec)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

func (a *App) executeValidCascadePlan(ctx context.Context, cols []map[string]any, levels map[int][]plannedCascadeRecord, valid map[string]bool, maxDepth int, deletedByCol map[string]map[string]bool) (int, error) {
	plannedByKey := map[string]plannedCascadeRecord{}
	for depth := 1; depth <= maxDepth; depth++ {
		for _, planned := range levels[depth] {
			plannedByKey[collectionID(cols[planned.colIdx])+"#"+planned.id] = planned
		}
	}
	deletedCount := 0
	for depth := maxDepth; depth >= 1; depth-- {
		for _, planned := range levels[depth] {
			key := collectionID(cols[planned.colIdx]) + "#" + planned.id
			if !valid[key] {
				continue
			}
			p := planned
			check := func(rec map[string]any) (bool, error) {
				return a.validatePlannedChain(ctx, cols, plannedByKey, p, rec)
			}
			deleted, err := a.deleteStoredRecordChecked(ctx, &cols[planned.colIdx], planned.id, check)
			if err != nil {
				return deletedCount, err
			}
			if deleted == nil {
				continue
			}
			a.deleteRecordFiles(ctx, cols[planned.colIdx], deleted)
			a.postDeleteHook(ctx, cols[planned.colIdx], deleted, nil)
			if collectionIsAuth(cols[planned.colIdx]) {
				a.syncAuthRecord(cols[planned.colIdx], "delete", deleted)
			}
			cid := collectionID(cols[planned.colIdx])
			if deletedByCol[cid] == nil {
				deletedByCol[cid] = map[string]bool{}
			}
			deletedByCol[cid][planned.id] = true
			deletedCount++
		}
	}
	return deletedCount, nil
}

func (a *App) deleteCascadeRoots(ctx context.Context, cols []map[string]any, levels map[int][]plannedCascadeRecord, targetIDs map[string]bool, targetCol map[string]any, deletedByCol map[string]map[string]bool) error {
	for _, planned := range levels[0] {
		deleted, err := a.deleteStoredRecordChecked(ctx, &cols[planned.colIdx], planned.id, nil)
		if err != nil {
			return err
		}
		if deleted == nil {
			continue
		}
		a.deleteRecordFiles(ctx, cols[planned.colIdx], deleted)
		a.postDeleteHook(ctx, cols[planned.colIdx], deleted, nil)
		if collectionIsAuth(cols[planned.colIdx]) {
			a.syncAuthRecord(cols[planned.colIdx], "delete", deleted)
		}
	}
	cid := collectionID(targetCol)
	if deletedByCol[cid] == nil {
		deletedByCol[cid] = map[string]bool{}
	}
	for id := range targetIDs {
		deletedByCol[cid][id] = true
	}
	return nil
}

// executeCascade plans, validates and deletes target records plus their
// cascade descendants. Replans seed from every deleted record (including
// descendants) to catch records written concurrently; ancestor validation
// skips branches detached from the deletion graph before their children run.
func (a *App) executeCascade(ctx context.Context, targetCol map[string]any, targetIDs map[string]bool) error {
	if len(targetIDs) == 0 {
		return nil
	}
	targetCID := collectionID(targetCol)
	deletedByCol := map[string]map[string]bool{}

	cols, levels, maxDepth, err := a.planCascadeFromRoots(ctx, map[string]map[string]bool{targetCID: targetIDs}, true)
	if err != nil {
		return err
	}
	valid, err := a.validateCascadePlan(ctx, cols, levels, maxDepth)
	if err != nil {
		return err
	}
	if _, err := a.executeValidCascadePlan(ctx, cols, levels, valid, maxDepth, deletedByCol); err != nil {
		return err
	}
	if err := a.deleteCascadeRoots(ctx, cols, levels, targetIDs, targetCol, deletedByCol); err != nil {
		return err
	}

	for {
		cols, levels, maxDepth, err = a.planCascadeFromRoots(ctx, deletedByCol, false)
		if err != nil {
			return err
		}
		if maxDepth == 0 {
			return nil
		}
		valid, err = a.validateCascadePlan(ctx, cols, levels, maxDepth)
		if err != nil {
			return err
		}
		deletedCount, err := a.executeValidCascadePlan(ctx, cols, levels, valid, maxDepth, deletedByCol)
		if err != nil {
			return err
		}
		if deletedCount == 0 {
			return nil
		}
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
