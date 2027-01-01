package migrate

import (
	"strings"
	"testing"
)

func TestCanonicalSchemaRejectsDuplicateKeysAtAnyDepth(t *testing.T) {
	for _, data := range []string{
		`{"fields": [{"name":"x", "name":"y"}]}`,
		`{"nested": {"x": 1, "x": 2}}`,
	} {
		if _, err := CanonicalSchema([]byte(data)); err == nil || !strings.Contains(err.Error(), "duplicate key") {
			t.Fatalf("CanonicalSchema(%s) error = %v, want duplicate key", data, err)
		}
	}
}

func TestCanonicalSchemaAcceptsValidJSON(t *testing.T) {
	got, err := CanonicalSchema([]byte(` { "b": 2, "a": [true, null] } `))
	if err != nil {
		t.Fatalf("CanonicalSchema returned error: %v", err)
	}
	if string(got) != `{"a":[true,null],"b":2}` {
		t.Fatalf("canonical = %s", got)
	}
}

func TestValidateRejectsNonObjectAndMissingCollectionIdentity(t *testing.T) {
	base := `{"format":1,"version":1,"name":"initial","operations":[{"action":"create","collection":%s}]}`
	for _, collection := range []string{`null`, `"collection"`, `[]`, `{"type":"base"}`} {
		if _, err := Parse([]byte(strings.Replace(base, "%s", collection, 1))); err == nil {
			t.Fatalf("Parse accepted collection %s", collection)
		}
	}
}

func TestStrictDecodeRejectsTrailingData(t *testing.T) {
	var got any
	if err := strictDecode([]byte(`{"ok":true} {"extra":true}`), &got, nil); err == nil {
		t.Fatal("strictDecode accepted trailing JSON")
	}
}

func TestChecksumBytesReturnsErrorForInvalidJSON(t *testing.T) {
	if checksum, err := ChecksumBytes([]byte(`{"version":`)); err == nil || checksum != "" {
		t.Fatalf("ChecksumBytes = %q, %v; want error and empty checksum", checksum, err)
	}
}

func TestNormalizeCollectionForCompareRetainsUserFields(t *testing.T) {
	col := map[string]any{"type": "base", "fields": []any{
		map[string]any{"id": "generated", "name": "id", "type": "text", "system": true},
		map[string]any{"id": "generated", "name": "title", "type": "text", "system": false, "required": false},
	}}
	got := normalizeCollectionForCompare(col)
	fields := got["fields"].([]any)
	if len(fields) != 1 || stringValue(fields[0].(map[string]any)["name"]) != "title" {
		t.Fatalf("normalized fields = %#v", fields)
	}
}

func TestValidateAcceptsCollectionDeleteNames(t *testing.T) {
	for _, id := range []string{"Posts_Archive", "Users2", "abc123def456789"} {
		m := `{"format":1,"version":1,"name":"delete","operations":[{"action":"delete","id":"` + id + `"}]}`
		if _, err := Parse([]byte(m)); err != nil {
			t.Fatalf("delete %q rejected: %v", id, err)
		}
	}
}

func TestNormalizeCollectionForCompareAuthDefaults(t *testing.T) {
	col := map[string]any{
		"type":      "auth",
		"otp":       map[string]any{"enabled": false, "duration": int64(180), "length": int64(8)},
		"mfa":       map[string]any{"enabled": false, "duration": int64(600), "rule": ""},
		"oauth2":    map[string]any{"enabled": false, "providers": []any{}, "mappedFields": map[string]any{"id": "", "name": "", "username": "", "avatarURL": ""}},
		"authToken": map[string]any{},
	}
	got := normalizeCollectionForCompare(migrationCollection(col))
	for _, key := range []string{"otp", "mfa", "oauth2", "authToken"} {
		if _, ok := got[key]; ok {
			t.Fatalf("default %s block remained: %#v", key, got[key])
		}
	}
}
