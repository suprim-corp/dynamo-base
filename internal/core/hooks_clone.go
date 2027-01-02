package core

func redactRecord(col map[string]any, rec map[string]any) map[string]any {
	out := deepCloneMap(rec)
	for _, field := range collectionFields(col) {
		if field.Type == "password" {
			delete(out, field.Name)
		}
	}
	delete(out, "tokenKey")
	return out
}

func deepCloneMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = deepCloneValue(value)
	}
	return out
}

func deepCloneValue(value any) any {
	switch x := value.(type) {
	case map[string]any:
		return deepCloneMap(x)
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = deepCloneValue(item)
		}
		return out
	case []string:
		return append([]string(nil), x...)
	default:
		return x
	}
}
