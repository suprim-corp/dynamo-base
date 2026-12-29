package core

import (
	"fmt"
	"regexp"
)

const (
	CollectionTypeBase = "base"
	CollectionTypeAuth = "auth"
	CollectionTypeView = "view"
)

const (
	defaultAuthTokenDuration = 432000 // 5 days, same as PocketBase
	defaultPasswordMinLength = 8
)

var (
	collectionNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	fieldNamePattern      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	idPattern             = regexp.MustCompile(`^[a-z0-9]+$`)
	emailPattern          = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	ruleKeys              = []string{"listRule", "viewRule", "createRule", "updateRule", "deleteRule"}
)

// FieldDef is the subset of PocketBase field metadata the service needs.
type FieldDef struct {
	Name       string
	Type       string
	Required   bool
	Hidden     bool
	System     bool
	PrimaryKey bool
	Min        int
	Max        int
	Cost       int
	Pattern    string
	Indexed    bool
	OnCreate   bool
	OnUpdate   bool
}

func collectionID(col map[string]any) string   { return strVal(col, "id") }
func collectionName(col map[string]any) string { return strVal(col, "name") }

func collectionType(col map[string]any) string {
	if t := strVal(col, "type"); t != "" {
		return t
	}
	return CollectionTypeBase
}

func collectionIsAuth(col map[string]any) bool {
	return collectionType(col) == CollectionTypeAuth
}

const maxIndexedFields = 20

// indexedFields returns the schema field names marked with indexed=true, in
// schema order.
func indexedFields(col map[string]any) []string {
	var out []string
	for _, f := range collectionFields(col) {
		if f.Indexed {
			out = append(out, f.Name)
		}
	}
	return out
}

func collectionFields(col map[string]any) []FieldDef {
	raw, ok := col["fields"].([]any)
	if !ok {
		return nil
	}
	out := make([]FieldDef, 0, len(raw))
	for _, el := range raw {
		if fm, ok := el.(map[string]any); ok {
			out = append(out, fieldDefFromMap(fm))
		}
	}
	return out
}

func fieldByName(col map[string]any, name string) (FieldDef, bool) {
	for _, f := range collectionFields(col) {
		if f.Name == name {
			return f, true
		}
	}
	return FieldDef{}, false
}

func fieldDefFromMap(m map[string]any) FieldDef {
	return FieldDef{
		Name:       strVal(m, "name"),
		Type:       strVal(m, "type"),
		Required:   boolVal(m, "required"),
		Hidden:     boolVal(m, "hidden"),
		System:     boolVal(m, "system"),
		PrimaryKey: boolVal(m, "primaryKey"),
		Min:        int(intVal(m, "min", 0)),
		Max:        int(intVal(m, "max", 0)),
		Cost:       int(intVal(m, "cost", 0)),
		Pattern:    strVal(m, "pattern"),
		Indexed:    boolVal(m, "indexed"),
		OnCreate:   boolVal(m, "onCreate"),
		OnUpdate:   boolVal(m, "onUpdate"),
	}
}

// collectionRule returns nil when the rule is absent or null (superuser only)
// and a pointer to the rule string otherwise.
func collectionRule(col map[string]any, key string) *string {
	raw, ok := col[key]
	if !ok || raw == nil {
		return nil
	}
	s, ok := raw.(string)
	if !ok {
		return nil
	}
	return &s
}

func newField(name, typ string, extra map[string]any) map[string]any {
	f := map[string]any{
		"id":          genID(),
		"name":        name,
		"type":        typ,
		"system":      false,
		"hidden":      false,
		"required":    false,
		"presentable": false,
	}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func defaultIDField() map[string]any {
	return newField("id", "text", map[string]any{
		"system":              true,
		"primaryKey":          true,
		"required":            true,
		"min":                 15,
		"max":                 15,
		"pattern":             "^[a-z0-9]+$",
		"autogeneratePattern": "[a-z0-9]{15}",
	})
}

func defaultPasswordField() map[string]any {
	return newField("password", "password", map[string]any{
		"system": true, "hidden": true, "required": true, "min": defaultPasswordMinLength, "max": 71, "cost": 0,
	})
}

func defaultTokenKeyField() map[string]any {
	return newField("tokenKey", "text", map[string]any{
		"system": true, "hidden": true, "required": true, "min": 30, "max": 60, "autogeneratePattern": "[a-zA-Z0-9]{50}",
	})
}

func defaultEmailField() map[string]any {
	return newField("email", "email", map[string]any{"system": true, "required": true})
}

func defaultEmailVisibilityField() map[string]any {
	return newField("emailVisibility", "bool", map[string]any{"system": true})
}

func defaultVerifiedField() map[string]any {
	return newField("verified", "bool", map[string]any{"system": true})
}

// ensureSystemFields injects the mandatory system fields for the collection
// type when the submitted schema omitted them.
func ensureSystemFields(col map[string]any) error {
	var fields []any
	if raw, exists := col["fields"]; exists && raw != nil {
		arr, ok := raw.([]any)
		if !ok {
			return fmt.Errorf("fields must be an array")
		}
		fields = arr
	}

	add := func(def map[string]any, prepend bool) {
		name := strVal(def, "name")
		for _, el := range fields {
			if fm, ok := el.(map[string]any); ok && strVal(fm, "name") == name {
				return
			}
		}
		if prepend {
			fields = append([]any{def}, fields...)
		} else {
			fields = append(fields, def)
		}
	}

	add(defaultIDField(), true)
	if collectionIsAuth(col) {
		add(defaultPasswordField(), false)
		add(defaultTokenKeyField(), false)
		add(defaultEmailField(), false)
		add(defaultEmailVisibilityField(), false)
		add(defaultVerifiedField(), false)
	}

	col["fields"] = fields
	return nil
}
