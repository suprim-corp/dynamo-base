package migrate

import "encoding/json"

func normalizeNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		return x.String()
	case map[string]any:
		for k, value := range x {
			x[k] = normalizeNumbers(value)
		}
	case []any:
		for i, value := range x {
			x[i] = normalizeNumbers(value)
		}
	}
	return v
}
