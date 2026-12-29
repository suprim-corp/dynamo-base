package core

import (
	"context"
	"errors"
	"fmt"
)

// validateRelationTargets resolves each relation field's collectionId against
// the existing collections (or the collection itself) and normalizes it to
// the target collection id.
func (a *App) validateRelationTargets(ctx context.Context, col map[string]any) error {
	fields, _ := col["fields"].([]any)
	verr := newValidationError()
	for _, el := range fields {
		fm, ok := el.(map[string]any)
		if !ok || strVal(fm, "type") != "relation" {
			continue
		}
		name := strVal(fm, "name")
		ref := strVal(fm, "collectionId")
		if ref == "" {
			continue
		}
		if ref == collectionID(col) || ref == collectionName(col) {
			fm["collectionId"] = collectionID(col)
			continue
		}
		target, err := a.st.GetCollection(ctx, ref)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				verr.add("fields", fmt.Sprintf("Field %q references unknown collection %q.", name, ref))
				continue
			}
			return err
		}
		fm["collectionId"] = collectionID(target)
	}
	if !verr.empty() {
		return verr
	}
	return nil
}

// referencingCollections lists collections that declare a relation pointing
// at targetCol, including legacy relations storing the collection name.
func (a *App) referencingCollections(ctx context.Context, targetCol map[string]any) ([]map[string]any, error) {
	cols, err := a.st.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	var out []map[string]any
	for _, col := range cols {
		if collectionID(col) == collectionID(targetCol) {
			continue
		}
		for _, f := range collectionFields(col) {
			if relationTargetsCollection(f, targetCol) {
				out = append(out, col)
				break
			}
		}
	}
	return out, nil
}
