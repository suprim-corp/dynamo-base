package core

import "context"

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
