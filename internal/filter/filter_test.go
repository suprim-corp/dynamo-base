package filter

import (
	"encoding/json"
	"testing"
	"time"
)

func rec(values map[string]any) map[string]any {
	return values
}

func TestMatchOperators(t *testing.T) {
	ctx := &Context{
		Record: rec(map[string]any{
			"title":  "Hello World",
			"views":  json.Number("42"),
			"active": true,
			"tags":   []any{"news", "go"},
			"meta":   map[string]any{"role": "admin"},
			"owner":  "user1",
		}),
		Auth: map[string]any{"id": "user1"},
		Body: map[string]any{"title": "Draft"},
		Now:  time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC),
	}

	cases := []struct {
		expr string
		want bool
	}{
		{`title = "Hello World"`, true},
		{`title != "Hello World"`, false},
		{`title ~ "world"`, true}, // LIKE is case-insensitive in PocketBase
		{`title !~ "xyz"`, true},
		{`views >= 42`, true},
		{`views > 42`, false},
		{`views < 100 && views >= 42`, true},
		{`active = true`, true},
		{`active = false`, false},
		{`tags ?= "go"`, true},
		{`tags ?= "rust"`, false},
		{`tags ~ "ew"`, true},
		{`meta.role = "admin"`, true},
		{`meta.role = "guest"`, false},
		{`owner = @request.auth.id`, true},
		{`@request.auth.id = "user1"`, true},
		{`@request.body.title = "Draft"`, true},
		{`missing = null`, true},
		{`missing != "x"`, true},
		{`title = 42`, false},
		{`@now > "2026-12-29 09:00:00.000Z"`, true},
		{`@day = 29`, true},
		// AND binds tighter than OR: false || (true && false) == false
		{`title = "nope" || active = true && views = 0`, false},
		// true || (anything) == true
		{`title = "Hello World" || active = false && views = 0`, true},
		{`(title = "Hello World" || active = false) && views = 42`, true},
		{`title = "nope" || (active = true && views = 42)`, true},
	}

	for _, tc := range cases {
		got, err := Match(tc.expr, ctx)
		if err != nil {
			t.Fatalf("Match(%q) error: %v", tc.expr, err)
		}
		if got != tc.want {
			t.Errorf("Match(%q) = %v, want %v", tc.expr, got, tc.want)
		}
	}
}

func TestMatchErrors(t *testing.T) {
	ctx := &Context{Record: map[string]any{}}
	if _, err := Match(`title = `, ctx); err == nil {
		t.Error("expected parse error for incomplete expression")
	}
	if _, err := Match(`unknownFunc(title) = "x"`, ctx); err == nil {
		t.Error("expected error for unsupported function")
	}
	if err := Validate(`title = "x"`); err != nil {
		t.Errorf("Validate valid expression: %v", err)
	}
	if err := Validate(`title = `); err == nil {
		t.Error("Validate should reject malformed expression")
	}
}

func TestSortRecords(t *testing.T) {
	records := []map[string]any{
		{"id": "a", "age": json.Number("30"), "name": "Charlie"},
		{"id": "b", "age": json.Number("20"), "name": "Bob"},
		{"id": "c", "age": json.Number("30"), "name": "Alice"},
	}

	if err := SortRecords(records, "-age,name"); err != nil {
		t.Fatalf("SortRecords: %v", err)
	}
	got := []string{records[0]["id"].(string), records[1]["id"].(string), records[2]["id"].(string)}
	want := []string{"c", "a", "b"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sorted order = %v, want %v", got, want)
		}
	}

	if _, err := ParseSort("title,,name"); err != nil {
		t.Errorf("ParseSort should ignore empty segments: %v", err)
	}
	if _, err := ParseSort("bad field"); err == nil {
		t.Error("ParseSort should reject whitespace inside a field")
	}
	if _, err := ParseSort("a,b,c,d,e,f,g,h,i"); err == nil {
		t.Error("ParseSort should enforce the 8 expression limit")
	}
}
