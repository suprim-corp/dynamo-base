package core

import (
	"strings"
	"testing"
)

func fileTestCollection() map[string]any {
	return map[string]any{
		"id":   "filetest0000001",
		"name": "files",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "avatar", "type": "file", "maxSelect": 1, "maxSize": 64, "mimeTypes": []any{"text/plain", "image/png"}},
			map[string]any{"name": "photos", "type": "file", "maxSelect": 2, "maxSize": 64, "mimeTypes": []any{"text/*"}},
		},
	}
}

func TestValidateFileFieldSchema(t *testing.T) {
	valid := map[string]any{"name": "f", "type": "file", "maxSelect": 2, "maxSize": 1024, "mimeTypes": []any{"image/png", "text/*"}, "thumbs": []any{"100x100", "0x300"}}
	if msg := validateFileFieldSchema(valid, "f"); msg != "" {
		t.Fatalf("valid schema rejected: %s", msg)
	}
	cases := []map[string]any{
		{"name": "f", "type": "file", "maxSelect": -1},
		{"name": "f", "type": "file", "maxSize": -1},
		{"name": "f", "type": "file", "mimeTypes": "text/plain"},
		{"name": "f", "type": "file", "mimeTypes": []any{"bad"}},
		{"name": "f", "type": "file", "thumbs": []any{"0x0"}},
		{"name": "f", "type": "file", "thumbs": []any{"bad"}},
	}
	for i, schema := range cases {
		if msg := validateFileFieldSchema(schema, "f"); msg == "" {
			t.Fatalf("case %d: invalid schema accepted: %v", i, schema)
		}
	}
}

func TestPrepareRecordFilesCreateUpdateAndModifiers(t *testing.T) {
	col := fileTestCollection()
	prep, err := prepareRecordFiles(col, nil, map[string]any{"title": "x"}, []FileUpload{
		{Field: "avatar", Filename: "hello.txt", Data: []byte("hello")},
		{Field: "photos", Filename: "one.txt", Data: []byte("one")},
		{Field: "photos", Filename: "two.txt", Data: []byte("two")},
	}, true)
	if err != nil {
		t.Fatalf("prepare create: %v", err)
	}
	if len(prep.Pending) != 3 {
		t.Fatalf("pending = %d, want 3", len(prep.Pending))
	}
	avatar, _ := prep.Values["avatar"].(string)
	if avatar == "" || !strings.Contains(avatar, "_hello.txt") {
		t.Fatalf("avatar value = %v", prep.Values["avatar"])
	}
	photos, _ := prep.Values["photos"].([]any)
	if len(photos) != 2 {
		t.Fatalf("photos = %v", prep.Values["photos"])
	}

	existing := map[string]any{"title": "x", "avatar": avatar, "photos": photos}
	if _, err := prepareRecordFiles(col, existing, nil, []FileUpload{
		{Field: "photos+", Filename: "three.txt", Data: []byte("three")},
	}, false); err == nil {
		t.Fatal("append must enforce maxSelect")
	}

	existing["photos"] = []any{photos[0]}
	prep, err = prepareRecordFiles(col, existing, map[string]any{"photos-": photos[0].(string)}, []FileUpload{
		{Field: "photos+", Filename: "two.txt", Data: []byte("two")},
	}, false)
	if err != nil {
		t.Fatalf("prepare subtract/append: %v", err)
	}
	final, _ := prep.Values["photos"].([]any)
	if len(final) != 1 || !strings.Contains(final[0].(string), "_two.txt") {
		t.Fatalf("subtract/append final = %v", final)
	}

	existing["photos"] = photos
	prep, err = prepareRecordFiles(col, existing, nil, []FileUpload{
		{Field: "avatar", Filename: "replace.txt", Data: []byte("new")},
	}, false)
	if err != nil {
		t.Fatalf("prepare replace: %v", err)
	}
	if prep.Values["avatar"] == avatar {
		t.Fatal("normal upload must replace existing single file")
	}
	if _, ok := prep.Values["photos"]; !ok {
		t.Fatal("untouched file field should be carried in prepared values")
	}

	if _, err := prepareRecordFiles(col, existing, map[string]any{"avatar": "injected.txt"}, nil, false); err == nil {
		t.Fatal("plain filename not present on existing record must be rejected")
	}
	if _, err := prepareRecordFiles(col, nil, map[string]any{"avatar": "injected.txt"}, nil, true); err == nil {
		t.Fatal("plain filename on create must be rejected")
	}
}

func TestValidateUploadRejectsSizeAndMime(t *testing.T) {
	col := fileTestCollection()
	field, _ := fieldByName(col, "avatar")
	if msg := func() string {
		_, msg := validateUpload(field, FileUpload{Filename: "big.txt", Data: []byte(strings.Repeat("a", 65))})
		return msg
	}(); msg == "" {
		t.Fatal("oversized upload accepted")
	}
	if msg := func() string {
		_, msg := validateUpload(field, FileUpload{Filename: "x.pdf", Data: []byte("%PDF-1.4 fake")})
		return msg
	}(); msg == "" {
		t.Fatal("disallowed MIME accepted")
	}
	if !FileFieldAllowsMime(field, "text/plain") || FileFieldAllowsMime(field, "application/pdf") {
		t.Fatal("mime allowlist mismatch")
	}
	if FileFieldMaxSize(FieldDef{}) != DefaultFileFieldMaxSize {
		t.Fatal("default max size mismatch")
	}
	if !isSafeStoredFilename("abc_photo.png") || isSafeStoredFilename("../x") || isSafeStoredFilename("a/b") {
		t.Fatal("stored filename safety check mismatch")
	}
	if got := sanitizeOriginalFilename("../../my photo?.png"); got != "my_photo_.png" {
		t.Fatalf("sanitized = %q", got)
	}
}
