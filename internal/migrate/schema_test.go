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
