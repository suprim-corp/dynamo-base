package core

import "strings"

func redactRecord(col map[string]any, rec map[string]any) map[string]any {
	out := deepCloneMap(rec)
	known := make(map[string]struct{}, len(collectionFields(col)))
	for _, field := range collectionFields(col) {
		known[field.Name] = struct{}{}
		if field.Type == "password" || explicitServerSecretField(field.Name) {
			delete(out, field.Name)
		}
	}
	for key := range out {
		if _, ok := known[key]; !ok && likelySecretField(key) {
			delete(out, key)
		}
	}
	return out
}

func explicitServerSecretField(name string) bool {
	switch name {
	case "password", "tokenKey":
		return true
	default:
		return false
	}
}

func likelySecretField(name string) bool {
	lower := strings.ToLower(name)
	normalized := strings.NewReplacer("_", "", "-", "").Replace(lower)
	if normalized == "" {
		return false
	}
	for _, part := range []string{"password", "token", "secret", "credential"} {
		if strings.Contains(normalized, part) {
			return true
		}
	}
	for _, exact := range []string{
		"apikey", "accesskey", "privatekey", "signingkey", "encryptionkey", "hash", "salt", "key",
	} {
		if normalized == exact || (exact != "key" && strings.HasSuffix(normalized, exact)) {
			return true
		}
	}
	return false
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
