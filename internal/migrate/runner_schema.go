package migrate

import (
	"encoding/json"
	"fmt"
	"sort"
)

func migrationCollection(in map[string]any) map[string]any {
	out := cloneValue(in).(map[string]any)
	for _, k := range []string{"created", "updated", "system", "indexGen", "indexSig", "indexBuildGen"} {
		delete(out, k)
	}
	if auth, ok := out["authToken"].(map[string]any); ok {
		delete(auth, "secret")
		if len(auth) == 0 {
			delete(out, "authToken")
		}
	}
	return out
}

func canonicalCollection(col map[string]any) (string, error) {
	data, err := json.Marshal(normalizeCollectionForCompare(migrationCollection(col)))
	if err != nil {
		return "", err
	}
	canonical, err := CanonicalSchema(data)
	if err != nil {
		return "", err
	}
	return string(canonical), nil
}

func normalizeCollectionForCompare(col map[string]any) map[string]any {
	out := cloneValue(col).(map[string]any)
	if stringValue(out["type"]) == "base" {
		delete(out, "type")
	}
	if fields, ok := out["fields"].([]any); ok {
		filtered := fields[:0]
		for _, raw := range fields {
			field, ok := raw.(map[string]any)
			if !ok {
				filtered = append(filtered, raw)
				continue
			}
			if boolValue(field["system"]) {
				switch stringValue(field["name"]) {
				case "id", "password", "tokenKey", "email", "emailVisibility", "verified":
					continue
				}
			}
			filtered = append(filtered, field)
			delete(field, "id")
			for key, value := range map[string]any{"system": false, "hidden": false, "required": false, "presentable": false, "min": int64(0), "max": int64(0), "cost": int64(0), "indexed": false, "onCreate": false, "onUpdate": false} {
				if sameJSON(field[key], value) {
					delete(field, key)
				}
			}
		}
		out["fields"] = filtered
	}
	if indexes, ok := out["indexes"].([]any); ok && len(indexes) == 0 {
		delete(out, "indexes")
	}
	for _, key := range []string{"listRule", "viewRule", "createRule", "updateRule", "deleteRule"} {
		if value, exists := out[key]; exists && value == nil {
			delete(out, key)
		}
	}
	if at, ok := out["authToken"].(map[string]any); ok && sameJSON(at["duration"], int64(432000)) {
		delete(at, "duration")
		if len(at) == 0 {
			delete(out, "authToken")
		}
	}
	if stringValue(out["type"]) == "auth" {
		if stringValue(out["authRule"]) == "" {
			delete(out, "authRule")
		}
		if pa, ok := out["passwordAuth"].(map[string]any); ok {
			if sameJSON(pa["enabled"], true) {
				delete(pa, "enabled")
			}
			if sameJSON(pa["identityFields"], []any{"email"}) {
				delete(pa, "identityFields")
			}
			if len(pa) == 0 {
				delete(out, "passwordAuth")
			}
		}
		for key, defaults := range map[string]map[string]any{
			"otp":    {"enabled": false, "duration": int64(180), "length": int64(8)},
			"mfa":    {"enabled": false, "duration": int64(600), "rule": ""},
			"oauth2": {"enabled": false, "providers": []any{}, "mappedFields": map[string]any{"id": "", "name": "", "username": "", "avatarURL": ""}},
		} {
			if cfg, ok := out[key].(map[string]any); ok {
				for field, value := range defaults {
					if sameJSON(cfg[field], value) {
						delete(cfg, field)
					}
				}
				if len(cfg) == 0 {
					delete(out, key)
				}
			}
		}
	}
	return out
}

func sameJSON(a, b any) bool {
	ax, ea := json.Marshal(a)
	bx, eb := json.Marshal(b)
	return ea == nil && eb == nil && string(ax) == string(bx)
}

func destructiveCollectionChanges(old, new map[string]any) []string {
	oldFields, newFields := fieldMap(old), fieldMap(new)
	var changes []string
	for name, of := range oldFields {
		nf, ok := newFields[name]
		if !ok {
			changes = append(changes, "field "+name+" removed")
			continue
		}
		ot, nt := stringValue(of["type"]), stringValue(nf["type"])
		if ot != nt {
			changes = append(changes, fmt.Sprintf("field %s type changed from %s to %s", name, ot, nt))
		}
		if !boolValue(of["required"]) && boolValue(nf["required"]) {
			changes = append(changes, "field "+name+" became required")
		}
		if boolValue(of["indexed"]) && !boolValue(nf["indexed"]) {
			changes = append(changes, "field "+name+" index removed")
		}
		oldMax, newMax := numericValue(of["max"]), numericValue(nf["max"])
		if newMax > 0 && (oldMax == 0 || newMax < oldMax) {
			changes = append(changes, "field "+name+" max reduced")
		}
		if ot == "relation" && stringValue(of["collectionId"]) != stringValue(nf["collectionId"]) {
			changes = append(changes, "relation "+name+" target changed")
		}
	}
	sort.Strings(changes)
	return changes
}

func fieldMap(col map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	fields, _ := col["fields"].([]any)
	for _, raw := range fields {
		if field, ok := raw.(map[string]any); ok {
			if name := stringValue(field["name"]); name != "" {
				out[name] = field
			}
		}
	}
	return out
}
func stringValue(v any) string { s, _ := v.(string); return s }
func boolValue(v any) bool     { b, _ := v.(bool); return b }
func numericValue(v any) int64 {
	switch n := v.(type) {
	case int:
		return int64(n)
	case int64:
		return n
	case float64:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}
func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, v := range x {
			out[k] = cloneValue(v)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, v := range x {
			out[i] = cloneValue(v)
		}
		return out
	default:
		return x
	}
}
