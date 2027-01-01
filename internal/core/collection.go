package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/store"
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
	Name          string
	Type          string
	Required      bool
	Hidden        bool
	System        bool
	PrimaryKey    bool
	Min           int
	Max           int
	Cost          int
	Pattern       string
	Indexed       bool
	OnCreate      bool
	OnUpdate      bool
	CollectionID  string
	MaxSelect     int
	MinSelect     int
	CascadeDelete bool
	DisplayFields []string
	MaxSize       int64
	MimeTypes     []string
	Protected     bool
	Thumbs        []string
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

// maxIndexedFields keeps a single record transaction under DynamoDB's
// 100-action limit: each field can contribute up to 3 index items on create
// and up to 6 delete/put actions on update, plus the record and guard items.
const maxIndexedFields = 15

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

func indexedFieldSpecs(col map[string]any) []store.IndexField {
	var out []store.IndexField
	for _, f := range collectionFields(col) {
		if f.Indexed {
			out = append(out, store.IndexField{Name: f.Name, Type: f.Type, Multi: f.Type == "relation" && f.MaxSelect > 1})
		}
	}
	return out
}

// indexSignature identifies the encoded index layout. It includes field types
// because the encoding/coercion of values depends on the declared type.
func indexSignature(col map[string]any) string {
	specs := indexedFieldSpecs(col)
	parts := make([]string, 0, len(specs))
	for _, f := range specs {
		part := f.Name + ":" + f.Type
		if f.Multi {
			part += ":multi"
		}
		parts = append(parts, part)
	}
	slices.Sort(parts)
	return strings.Join(parts, "|")
}

// indexesReady reports whether the active index generation matches the
// current schema. While a generation is being built or after an interrupted
// rebuild, queries must fall back to scanning until the switch completes.
func indexesReady(col map[string]any) bool {
	return strVal(col, "indexBuildGen") == "" && strVal(col, "indexGen") != "" &&
		strVal(col, "indexSig") == indexSignature(col)
}

// recordIndexState returns the index generation writes must update: the
// generation being built when a rebuild is pending, otherwise the active one.
func recordIndexState(col map[string]any) store.RecordIndex {
	gen := strVal(col, "indexBuildGen")
	if gen == "" {
		gen = strVal(col, "indexGen")
	}
	return store.RecordIndex{
		Generation: gen,
		Fields:     indexedFieldSpecs(col),
		ActiveGen:  strVal(col, "indexGen"),
		BuildGen:   strVal(col, "indexBuildGen"),
	}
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
		Name:          strVal(m, "name"),
		Type:          strVal(m, "type"),
		Required:      boolVal(m, "required"),
		Hidden:        boolVal(m, "hidden"),
		System:        boolVal(m, "system"),
		PrimaryKey:    boolVal(m, "primaryKey"),
		Min:           int(intVal(m, "min", 0)),
		Max:           int(intVal(m, "max", 0)),
		Cost:          int(intVal(m, "cost", 0)),
		Pattern:       strVal(m, "pattern"),
		Indexed:       boolVal(m, "indexed"),
		OnCreate:      boolVal(m, "onCreate"),
		OnUpdate:      boolVal(m, "onUpdate"),
		CollectionID:  strVal(m, "collectionId"),
		MaxSelect:     int(intVal(m, "maxSelect", 1)),
		MinSelect:     int(intVal(m, "minSelect", 0)),
		CascadeDelete: boolVal(m, "cascadeDelete"),
		DisplayFields: stringListVal(m["displayFields"]),
		MaxSize:       intVal(m, "maxSize", 0),
		MimeTypes:     stringListVal(m["mimeTypes"]),
		Protected:     boolVal(m, "protected"),
		Thumbs:        stringListVal(m["thumbs"]),
	}
}

// SchemaFields returns the collection field definitions.
func SchemaFields(col map[string]any) []FieldDef {
	return collectionFields(col)
}

func stringListVal(v any) []string {
	vals, ok := toStringSlice(v)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(vals))
	for _, el := range vals {
		out = append(out, fmt.Sprint(el))
	}
	return out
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
