package api

import (
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestMultipartValuesToBodyClearsEmptyTypedFields(t *testing.T) {
	fields := map[string]core.FieldDef{
		"score":  {Name: "score", Type: "number"},
		"status": {Name: "status", Type: "select"},
		"owner":  {Name: "owner", Type: "relation"},
		"meta":   {Name: "meta", Type: "json"},
		"due":    {Name: "due", Type: "date"},
		"note":   {Name: "note", Type: "text"},
		"active": {Name: "active", Type: "bool"},
	}
	values := map[string][]string{
		"score":  {""},
		"status": {""},
		"owner":  {""},
		"meta":   {""},
		"due":    {""},
		"note":   {""},
		"active": {"false"},
	}
	body := multipartValuesToBody(fields, values)

	for _, key := range []string{"score", "status", "owner", "meta", "due"} {
		value, ok := body[key]
		if !ok || value != nil {
			t.Fatalf("%s = %#v, want nil to clear the field", key, value)
		}
	}
	if body["note"] != "" {
		t.Fatalf("note = %#v, want empty text preserved", body["note"])
	}
	if body["active"] != false {
		t.Fatalf("active = %#v, want false", body["active"])
	}
}

func TestMultipartValuesToBodyKeepsMultiValuesAndModifiers(t *testing.T) {
	fields := map[string]core.FieldDef{
		"tags":   {Name: "tags", Type: "select"},
		"photos": {Name: "photos", Type: "file"},
	}
	values := map[string][]string{
		"tags":    {"one", "two"},
		"photos-": {"old-a", "old-b"},
	}
	body := multipartValuesToBody(fields, values)

	tags, ok := body["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "one" || tags[1] != "two" {
		t.Fatalf("tags = %#v, want [one two]", body["tags"])
	}
	removed, ok := body["photos-"].([]any)
	if !ok || len(removed) != 2 || removed[0] != "old-a" || removed[1] != "old-b" {
		t.Fatalf("photos- = %#v, want [old-a old-b]", body["photos-"])
	}
}
