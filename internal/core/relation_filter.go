package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

// relationResolver caches target collection metadata and records loaded for
// join filters during a single request.
type relationResolver struct {
	app  *App
	cols map[string]map[string]any
	recs map[string]map[string]map[string]any
}

func newRelationResolver(app *App) *relationResolver {
	return &relationResolver{
		app:  app,
		cols: map[string]map[string]any{},
		recs: map[string]map[string]map[string]any{},
	}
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

// contextFor resolves raw target records for trusted server rules.
func (r *relationResolver) contextFor(ctx context.Context, col, rec map[string]any, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, nil, false, exprs...)
}

// filterContextFor resolves target records for user filters: each target must
// satisfy its viewRule and is presented with hidden/auth fields stripped.
func (r *relationResolver) filterContextFor(ctx context.Context, col, rec map[string]any, actor *Actor, exprs ...string) (map[string]any, error) {
	return r.resolve(ctx, col, rec, actor, true, exprs...)
}

func (r *relationResolver) resolve(ctx context.Context, col, rec map[string]any, actor *Actor, applyVisibility bool, exprs ...string) (map[string]any, error) {
	if !strings.Contains(strings.Join(exprs, " "), ".") {
		return nil, nil
	}
	out := map[string]any{}
	for _, f := range collectionFields(col) {
		if f.Type != "relation" {
			continue
		}
		used := false
		for _, expr := range exprs {
			if strings.Contains(expr, f.Name+".") {
				used = true
				break
			}
		}
		if !used {
			continue
		}
		ids := relationIDs(rec, f.Name)
		if len(ids) == 0 {
			continue
		}
		target, err := r.collection(ctx, f.CollectionID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		found, err := r.records(ctx, collectionID(target), ids)
		if err != nil {
			return nil, err
		}
		visible := make([]any, 0, len(ids))
		for _, id := range ids {
			targetRec, ok := found[id]
			if !ok {
				continue
			}
			if applyVisibility {
				ok, err = r.app.actorCanViewRecord(ctx, target, targetRec, actor, r)
				if err != nil {
					return nil, err
				}
				if !ok {
					continue
				}
				visible = append(visible, presentRecord(target, targetRec, actor, false))
			} else {
				visible = append(visible, targetRec)
			}
		}
		if len(visible) == 0 {
			continue
		}
		if f.MaxSelect <= 1 {
			out[f.Name] = visible[0]
			continue
		}
		out[f.Name] = visible
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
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
