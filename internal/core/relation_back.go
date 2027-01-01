package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	maxBackRelationRecords = 1000
	maxBackRelationScan    = 10000
)

type backRelation struct {
	name  string
	col   map[string]any
	field FieldDef
}

func (r *relationResolver) backRelationsFor(ctx context.Context, target map[string]any) ([]backRelation, error) {
	key := collectionID(target)
	if r.back != nil {
		if rels, ok := r.back[key]; ok {
			return rels, nil
		}
	}
	if r.back == nil {
		r.back = map[string][]backRelation{}
	}
	collections, err := r.app.st.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	rels := make([]backRelation, 0)
	for _, source := range collections {
		for _, field := range collectionFields(source) {
			if field.Type != "relation" || field.CollectionID == "" {
				continue
			}
			if field.CollectionID != collectionID(target) && field.CollectionID != collectionName(target) {
				continue
			}
			rels = append(rels, backRelation{
				name:  collectionName(source) + "_via_" + field.Name,
				col:   source,
				field: field,
			})
		}
	}
	r.back[key] = rels
	return rels, nil
}

func (r *relationResolver) descriptor(ctx context.Context, col map[string]any, name string) (FieldDef, map[string]any, bool, error) {
	if field, ok := fieldByName(col, name); ok && field.Type == "relation" {
		target, err := r.collection(ctx, field.CollectionID)
		return field, target, false, err
	}
	rels, err := r.backRelationsFor(ctx, col)
	if err != nil {
		return FieldDef{}, nil, false, err
	}
	for _, rel := range rels {
		if rel.name == name {
			if !rel.field.Indexed || !indexesReady(rel.col) {
				return FieldDef{}, nil, true, &ValidationError{Fields: map[string]string{
					"filter": fmt.Sprintf("Back-relation %q requires an indexed relation field.", name),
				}}
			}
			return rel.field, rel.col, true, nil
		}
	}
	return FieldDef{}, nil, false, nil
}

func (r *relationResolver) relationRecords(ctx context.Context, col, rec map[string]any, name string, actor *Actor, errorField string) ([]map[string]any, map[string]any, FieldDef, bool, error) {
	field, target, back, err := r.descriptor(ctx, col, name)
	if err != nil || target == nil {
		return nil, target, field, back, err
	}
	if !back {
		if actor != nil && !actor.IsSuper() && field.Hidden {
			return nil, target, field, back, nil
		}
		ids := relationIDs(rec, name)
		found, err := r.records(ctx, collectionID(target), ids)
		if err != nil {
			return nil, target, field, back, err
		}
		out := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			if item := found[id]; item != nil {
				out = append(out, item)
			}
		}
		return out, target, field, back, nil
	}

	query := store.RecordQuery{
		CollectionID: collectionID(target),
		IndexGen:     strVal(target, "indexGen"),
		Mode:         store.QueryEq,
		Field:        field.Name,
		EqValue:      strVal(rec, "id"),
		Ascending:    true,
	}
	out := make([]map[string]any, 0)
	rawCount := 0
	for {
		if actor != nil && !actor.IsSuper() && field.Hidden {
			return nil, target, field, back, nil
		}
		batch, err := r.app.st.QueryRecords(ctx, query)
		if err != nil {
			return nil, target, field, back, err
		}
		for _, candidate := range batch.Items {
			rawCount++
			if rawCount > maxBackRelationScan || len(out) >= maxBackRelationRecords {
				return nil, target, field, back, &ValidationError{Fields: map[string]string{
					errorField: fmt.Sprintf("Back-relation %q has more than %d records.", name, maxBackRelationRecords),
				}}
			}
			if actor != nil && !actor.IsSuper() {
				ok, err := r.app.actorCanViewRecord(ctx, target, candidate.Record, actor, r)
				if err != nil {
					return nil, target, field, back, err
				}
				if !ok {
					continue
				}
			}
			out = append(out, candidate.Record)
		}
		if batch.NextCursor == "" {
			break
		}
		query.Cursor = batch.NextCursor
	}
	return out, target, field, back, nil
}

func (r *relationResolver) validatePath(ctx context.Context, col map[string]any, parts []string, fieldKey string) error {
	if len(parts) == 0 {
		return nil
	}
	if len(parts) == 1 {
		if _, ok := fieldByName(col, parts[0]); !ok {
			switch parts[0] {
			case "id", "created", "updated", "collectionId", "collectionName":
				return nil
			default:
				return &ValidationError{Fields: map[string]string{fieldKey: fmt.Sprintf("Invalid relation path field %q.", parts[0])}}
			}
		}
		return nil
	}
	field, target, back, err := r.descriptor(ctx, col, parts[0])
	if err != nil {
		var verr *ValidationError
		if errors.As(err, &verr) {
			verr.Fields = map[string]string{fieldKey: verr.Fields["filter"]}
		}
		return err
	}
	if target == nil || field.Name == "" {
		return &ValidationError{Fields: map[string]string{fieldKey: fmt.Sprintf("Invalid relation path field %q.", parts[0])}}
	}
	if back && (!field.Indexed || !indexesReady(target)) {
		return &ValidationError{Fields: map[string]string{fieldKey: fmt.Sprintf("Back-relation %q requires an indexed relation field.", parts[0])}}
	}
	return r.validatePath(ctx, target, parts[1:], fieldKey)
}

func relationPathIdentifiers(expr string) [][]string {
	paths := make([][]string, 0)
	for _, ident := range filter.Identifiers(expr) {
		if strings.HasPrefix(ident, "@") {
			continue
		}
		parts := strings.Split(ident, ".")
		if len(parts) > 1 {
			paths = append(paths, parts)
		}
	}
	return paths
}
