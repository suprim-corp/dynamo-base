package core

import (
	"fmt"
)

// buildRelationValue normalizes a submitted relation value for single or
// multiple relation fields, including PocketBase's set modifiers.
func buildRelationValue(f FieldDef, current, raw any, modifier string) (any, string) {
	vals, ok := toStringSlice(raw)
	if !ok {
		return nil, "Must be a string or an array of strings."
	}
	maxSelect := f.MaxSelect
	if maxSelect <= 0 {
		maxSelect = 1
	}

	if maxSelect == 1 && modifier == "" {
		if len(vals) > 1 {
			return nil, "Must be a single record id."
		}
		value := ""
		if len(vals) == 1 {
			value = fmt.Sprint(vals[0])
		}
		if value == "" && f.MinSelect > 0 {
			return nil, fmt.Sprintf("Must select at least %d records.", f.MinSelect)
		}
		return value, ""
	}

	var out []any
	if maxSelect == 1 {
		out = relationValues(current)
	} else {
		out = relationValues(current)
	}
	switch modifier {
	case "append":
		out = appendUnique(out, vals...)
	case "prepend":
		out = appendUnique(append([]any{}, vals...), out...)
	case "subtract":
		remove := map[string]bool{}
		for _, v := range vals {
			remove[fmt.Sprint(v)] = true
		}
		kept := out[:0]
		for _, v := range out {
			if !remove[fmt.Sprint(v)] {
				kept = append(kept, v)
			}
		}
		out = kept
	default:
		out = appendUnique(nil, vals...)
	}

	if maxSelect == 1 {
		if len(out) > 1 {
			return nil, "Must be a single record id."
		}
		if len(out) == 0 {
			if f.MinSelect > 0 {
				return nil, fmt.Sprintf("Must select at least %d records.", f.MinSelect)
			}
			return "", ""
		}
		return fmt.Sprint(out[0]), ""
	}
	if f.MinSelect > 0 && len(out) < f.MinSelect {
		return nil, fmt.Sprintf("Must select at least %d records.", f.MinSelect)
	}
	if len(out) > maxSelect {
		return nil, fmt.Sprintf("Must select at most %d records.", maxSelect)
	}
	if out == nil {
		out = []any{}
	}
	return out, ""
}

func relationValues(v any) []any {
	vals, ok := toStringSlice(v)
	if !ok {
		return nil
	}
	return vals
}

func appendUnique(base []any, extra ...any) []any {
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]any, 0, len(base)+len(extra))
	for _, v := range base {
		s := fmt.Sprint(v)
		if !seen[s] {
			seen[s] = true
			out = append(out, v)
		}
	}
	for _, v := range extra {
		s := fmt.Sprint(v)
		if !seen[s] {
			seen[s] = true
			out = append(out, v)
		}
	}
	return out
}

func relationIDs(rec map[string]any, field string) []string {
	raw, ok := rec[field]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, el := range v {
			if s, ok := el.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return append([]string{}, v...)
	}
	return nil
}
