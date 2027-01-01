package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

type relationResolver struct {
	app  *App
	cols map[string]map[string]any
	recs map[string]map[string]map[string]any
	back map[string][]backRelation
}

func newRelationResolver(app *App) *relationResolver {
	return &relationResolver{app: app, cols: map[string]map[string]any{}, recs: map[string]map[string]map[string]any{}, back: map[string][]backRelation{}}
}
func (a *App) ruleContext(ctx context.Context, col, rec map[string]any, actor *Actor, body map[string]any, rule string) *filter.Context {
	fctx := &filter.Context{Record: rec, Auth: actor.AuthMap(), Body: body}
	if rule != "" {
		if rels, err := newRelationResolver(a).contextFor(ctx, col, rec, rule); err == nil {
			fctx.Relations = rels
		}
	}
	return fctx
}
func (r *relationResolver) contextFor(ctx context.Context, col, rec map[string]any, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, nil, false, exprs...)
}
func (r *relationResolver) filterContextFor(ctx context.Context, col, rec map[string]any, actor *Actor, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, actor, true, exprs...)
}

func (r *relationResolver) resolve(ctx context.Context, col, rec map[string]any, actor *Actor, visible bool, exprs ...string) (map[string]any, error) {
	joined := strings.Join(exprs, " ")
	if !strings.Contains(joined, ".") {
		return nil, nil
	}
	out := map[string]any{}
	for _, parts := range relationPathIdentifiers(joined) {
		resolved, err := r.resolvePath(ctx, col, rec, parts, actor, visible)
		if err != nil {
			return nil, err
		}
		for key, value := range resolved {
			mergeRelationValue(out, key, value)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (r *relationResolver) resolvePath(ctx context.Context, col, rec map[string]any, parts []string, actor *Actor, visible bool) (map[string]any, error) {
	if len(parts) < 2 {
		return nil, nil
	}
	if err := r.validatePath(ctx, col, parts, "filter"); err != nil {
		return nil, err
	}
	name := parts[0]
	field, target, _, err := r.descriptor(ctx, col, name)
	if err != nil {
		return nil, err
	}
	if visible && actor != nil && !actor.IsSuper() && field.Hidden {
		return nil, nil
	}
	related, target, field, _, err := r.relationRecords(ctx, col, rec, name, actor, "filter")
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	values := make([]any, 0, len(related))
	for _, item := range related {
		if visible {
			ok, err := r.app.actorCanViewRecord(ctx, target, item, actor, r)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		value := item
		if visible {
			value = presentRecord(target, item, actor, false)
		}
		if len(parts) > 2 {
			nested, err := r.resolvePath(ctx, target, item, parts[1:], actor, visible)
			if err != nil {
				return nil, err
			}
			value = cloneRecord(value)
			for key, nestedValue := range nested {
				value[key] = nestedValue
			}
		}
		values = append(values, value)
	}
	if len(values) == 0 {
		return nil, nil
	}
	if field.MaxSelect <= 1 && !strings.Contains(name, "_via_") {
		return map[string]any{name: values[0]}, nil
	}
	return map[string]any{name: values}, nil
}

func mergeRelationValue(dst map[string]any, key string, value any) {
	incomingMap, incomingIsMap := value.(map[string]any)
	currentMap, currentIsMap := dst[key].(map[string]any)
	if incomingIsMap && currentIsMap {
		for child, childValue := range incomingMap {
			mergeRelationValue(currentMap, child, childValue)
		}
		return
	}
	incomingList, incomingIsList := value.([]any)
	currentList, currentIsList := dst[key].([]any)
	if incomingIsList && currentIsList {
		incomingHasMaps := relationListHasMaps(incomingList)
		currentHasMaps := relationListHasMaps(currentList)
		if incomingHasMaps != currentHasMaps {
			if incomingHasMaps {
				dst[key] = incomingList
			}
			return
		}
		for _, incomingItem := range incomingList {
			incomingRecord, ok := incomingItem.(map[string]any)
			if !ok {
				continue
			}
			merged := false
			for index, currentItem := range currentList {
				currentRecord, ok := currentItem.(map[string]any)
				if !ok || strVal(currentRecord, "id") != strVal(incomingRecord, "id") || strVal(currentRecord, "id") == "" {
					continue
				}
				for child, childValue := range incomingRecord {
					mergeRelationValue(currentRecord, child, childValue)
				}
				currentList[index] = currentRecord
				merged = true
				break
			}
			if !merged {
				currentList = append(currentList, incomingItem)
			}
		}
		dst[key] = currentList
		return
	}
	if !incomingIsMap && !incomingIsList {
		if currentIsMap {
			return
		}
		dst[key] = value
		return
	}
	if incomingIsMap {
		dst[key] = incomingMap
		return
	}
	if _, exists := dst[key]; !exists {
		dst[key] = value
	}
}

func cloneRecord(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func relationListHasMaps(items []any) bool {
	for _, item := range items {
		if _, ok := item.(map[string]any); ok {
			return true
		}
	}
	return false
}

func (r *relationResolver) collection(ctx context.Context, id string) (map[string]any, error) {
	if col, ok := r.cols[id]; ok {
		return col, nil
	}
	col, err := r.app.st.GetCollection(ctx, id)
	if err != nil {
		return nil, err
	}
	r.cols[id] = col
	return col, nil
}
func (r *relationResolver) records(ctx context.Context, colID string, ids []string) (map[string]map[string]any, error) {
	cached := r.recs[colID]
	if cached == nil {
		cached = map[string]map[string]any{}
		r.recs[colID] = cached
	}
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := cached[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		loaded, err := r.app.st.GetRecords(ctx, colID, missing)
		if err != nil {
			return nil, err
		}
		for _, id := range missing {
			cached[id] = loaded[id]
		}
	}
	out := make(map[string]map[string]any, len(ids))
	for _, id := range ids {
		if rec := cached[id]; rec != nil {
			out[id] = rec
		}
	}
	return out, nil
}
