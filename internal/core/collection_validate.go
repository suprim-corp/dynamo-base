package core

import (
	"fmt"
	"strings"
)

func applyAuthDefaults(col map[string]any) {
	if _, ok := col["authRule"]; !ok {
		col["authRule"] = ""
	}

	at, _ := col["authToken"].(map[string]any)
	if at == nil {
		at = map[string]any{}
	}
	if strVal(at, "secret") == "" {
		at["secret"] = genSecretKey()
	}
	if _, ok := at["duration"]; !ok {
		at["duration"] = int64(defaultAuthTokenDuration)
	}
	col["authToken"] = at

	pa, _ := col["passwordAuth"].(map[string]any)
	if pa == nil {
		pa = map[string]any{}
	}
	if _, ok := pa["enabled"]; !ok {
		pa["enabled"] = true
	}
	if _, ok := pa["identityFields"]; !ok {
		pa["identityFields"] = []any{"email"}
	}
	col["passwordAuth"] = pa
	applyAuthExtraDefaults(col)
}

func indexableFieldType(ftype string) bool {
	switch ftype {
	case "text", "email", "url", "editor", "number", "bool", "date", "select", "relation":
		return true
	}
	return false
}

func validateCollection(col map[string]any) error {
	verr := newValidationError()

	name := strVal(col, "name")
	if name == "" || !collectionNamePattern.MatchString(name) {
		verr.add("name", "Invalid or missing collection name.")
	} else if strings.HasPrefix(name, "_") && name != SuperusersCollection {
		verr.add("name", "Collection name is reserved.")
	}

	typ := collectionType(col)
	switch typ {
	case CollectionTypeBase, CollectionTypeAuth:
	case CollectionTypeView:
		verr.add("type", "View collections are not supported.")
	default:
		verr.add("type", "Unsupported collection type.")
	}

	for _, key := range append(append([]string{}, ruleKeys...), "authRule") {
		if v, ok := col[key]; ok && v != nil {
			if _, isStr := v.(string); !isStr {
				verr.add(key, "Must be a string or null.")
			}
		}
	}

	indexedCount := 0
	fields, ok := col["fields"].([]any)
	if !ok {
		verr.add("fields", "Must be an array.")
	} else {
		seen := map[string]bool{}
		for i, el := range fields {
			fm, ok := el.(map[string]any)
			if !ok {
				verr.add("fields", fmt.Sprintf("Field %d must be an object.", i))
				continue
			}
			fname := strVal(fm, "name")
			ftype := strVal(fm, "type")
			if fname == "" || !fieldNamePattern.MatchString(fname) {
				verr.add("fields", fmt.Sprintf("Invalid field name %q.", fname))
				continue
			}
			if ftype == "" {
				verr.add("fields", fmt.Sprintf("Field %q is missing a type.", fname))
				continue
			}
			if fname == "collectionId" || fname == "collectionName" || fname == "expand" {
				verr.add("fields", fmt.Sprintf("Field name %q is reserved.", fname))
				continue
			}
			if ftype == "relation" {
				if strVal(fm, "collectionId") == "" {
					verr.add("fields", fmt.Sprintf("Field %q: relation collectionId is required.", fname))
					continue
				}
				maxSelect := intVal(fm, "maxSelect", 1)
				if maxSelect < 1 {
					verr.add("fields", fmt.Sprintf("Field %q: maxSelect must be at least 1.", fname))
					continue
				}
				if intVal(fm, "minSelect", 0) > maxSelect {
					verr.add("fields", fmt.Sprintf("Field %q: minSelect cannot exceed maxSelect.", fname))
					continue
				}
				if rawIndexed, exists := fm["indexed"]; exists {
					if indexed, isBool := rawIndexed.(bool); isBool && indexed && maxSelect > 1 {
						verr.add("fields", fmt.Sprintf("Field %q: multi-relation fields cannot be indexed.", fname))
						continue
					}
				}
			}
			if ftype == "file" {
				if msg := validateFileFieldSchema(fm, fname); msg != "" {
					verr.add("fields", msg)
					continue
				}
			}
			if seen[fname] {
				verr.add("fields", fmt.Sprintf("Duplicate field name %q.", fname))
				continue
			}
			seen[fname] = true

			if rawIndexed, exists := fm["indexed"]; exists {
				indexed, isBool := rawIndexed.(bool)
				if !isBool {
					verr.add("fields", fmt.Sprintf("Field %q: indexed must be a boolean.", fname))
					continue
				}
				if !indexed {
					continue
				}
				if !indexableFieldType(ftype) {
					verr.add("fields", fmt.Sprintf("Field %q cannot be indexed (type %q).", fname, ftype))
					continue
				}
				if ftype == "select" {
					maxSelect := intVal(fm, "maxSelect", 1)
					if maxSelect == 0 {
						maxSelect = 1
					}
					if maxSelect > 1 {
						verr.add("fields", fmt.Sprintf("Field %q: multi-select fields cannot be indexed.", fname))
						continue
					}
				}
				if boolVal(fm, "primaryKey") {
					verr.add("fields", fmt.Sprintf("Field %q: primary key field cannot be indexed.", fname))
					continue
				}
				indexedCount++
			}
		}
	}
	if indexedCount > maxIndexedFields {
		verr.add("fields", fmt.Sprintf("Too many indexed fields (max %d).", maxIndexedFields))
	}
	validateAuthExtraOptions(col, verr)

	if !verr.empty() {
		return verr
	}
	return nil
}
