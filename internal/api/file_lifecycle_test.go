package api_test

import (
	"net/http"
	"testing"
)

func TestFileUpdateDeleteCleanupAndRollback(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	col := e.createFileCollection(su)
	colID, _ := col["id"].(string)
	recPath := "/api/collections/documents/records"

	status, rec := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"Lifecycle"}}, []multipartFile{
		{Field: "avatar", Name: "old.txt", Data: []byte("old avatar")},
		{Field: "photos", Name: "one.txt", Data: []byte("one")},
		{Field: "photos", Name: "two.txt", Data: []byte("two")},
	})
	if status != http.StatusOK {
		t.Fatalf("create = %d %v", status, rec)
	}
	recID, _ := rec["id"].(string)
	oldAvatar := fileFieldNames(rec, "avatar")[0]
	oldPhotos := fileFieldNames(rec, "photos")

	// An unchosen browser file input arrives as filename="" and must not
	// clear the existing field or delete its object.
	status, unchanged := e.doMultipart(http.MethodPatch, recPath+"/"+recID, "", map[string][]string{"title": {"Renamed"}}, []multipartFile{
		{Field: "avatar", Name: "", Data: nil},
	})
	if status != http.StatusOK || fileFieldNames(unchanged, "avatar")[0] != oldAvatar || e.blobs.Len() != 3 {
		t.Fatalf("empty filename patch changed files: status=%d rec=%v blobs=%d", status, unchanged, e.blobs.Len())
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+oldAvatar, ""); status != http.StatusOK || string(data) != "old avatar" {
		t.Fatalf("avatar after empty filename patch = %d %q", status, data)
	}

	status, updated := e.doMultipart(http.MethodPatch, recPath+"/"+recID, "", nil, []multipartFile{
		{Field: "avatar", Name: "new.txt", Data: []byte("new avatar")},
	})
	if status != http.StatusOK {
		t.Fatalf("replace avatar = %d %v", status, updated)
	}
	newAvatar := fileFieldNames(updated, "avatar")[0]
	if newAvatar == oldAvatar || e.blobs.Len() != 3 {
		t.Fatalf("avatar replace old=%q new=%q blobs=%d", oldAvatar, newAvatar, e.blobs.Len())
	}
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+recID+"/"+oldAvatar, ""); status != http.StatusNotFound {
		t.Fatalf("old avatar status = %d, want 404", status)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+newAvatar, ""); status != http.StatusOK || string(data) != "new avatar" {
		t.Fatalf("new avatar download = %d %q", status, data)
	}

	status, appended := e.doMultipart(http.MethodPatch, recPath+"/"+recID, "", nil, []multipartFile{
		{Field: "photos+", Name: "three.txt", Data: []byte("three")},
	})
	if status != http.StatusOK || len(fileFieldNames(appended, "photos")) != 3 {
		t.Fatalf("append photo = %d %v", status, appended)
	}
	photosAfterAppend := fileFieldNames(appended, "photos")
	status, removed := e.doMultipart(http.MethodPatch, recPath+"/"+recID, "", map[string][]string{
		"photos-": {oldPhotos[0]},
	}, nil)
	if status != http.StatusOK || len(fileFieldNames(removed, "photos")) != 2 {
		t.Fatalf("remove photo = %d %v", status, removed)
	}
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+recID+"/"+oldPhotos[0], ""); status != http.StatusNotFound {
		t.Fatalf("removed photo status = %d, want 404", status)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+photosAfterAppend[2], ""); status != http.StatusOK || string(data) != "three" {
		t.Fatalf("appended photo download = %d %q", status, data)
	}

	status, first := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"First"}, "id": {"rollback0000001"}}, []multipartFile{
		{Field: "avatar", Name: "first.txt", Data: []byte("first")},
	})
	if status != http.StatusOK {
		t.Fatalf("rollback first create = %d %v", status, first)
	}
	before := e.blobs.Len()
	status, out := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"Duplicate"}, "id": {"rollback0000001"}}, []multipartFile{
		{Field: "avatar", Name: "duplicate.txt", Data: []byte("duplicate")},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("duplicate create = %d %v", status, out)
	}
	if e.blobs.Len() != before {
		t.Fatalf("failed create leaked blob: before=%d after=%d", before, e.blobs.Len())
	}

	if status, _ := e.do(http.MethodDelete, recPath+"/"+recID, su, nil); status != http.StatusNoContent {
		t.Fatalf("delete record status = %d", status)
	}
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+recID+"/"+newAvatar, ""); status != http.StatusNotFound {
		t.Fatalf("deleted avatar status = %d, want 404", status)
	}
	if e.blobs.Len() != 1 {
		t.Fatalf("blobs after record delete = %d, want 1", e.blobs.Len())
	}

	if status, _ := e.do(http.MethodDelete, "/api/collections/documents/truncate", su, nil); status != http.StatusNoContent {
		t.Fatalf("truncate status = %d", status)
	}
	if e.blobs.Len() != 0 {
		t.Fatalf("blobs after truncate = %d, want 0", e.blobs.Len())
	}
	if status, _ := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"ForDelete"}}, []multipartFile{
		{Field: "avatar", Name: "delete.txt", Data: []byte("delete")},
	}); status != http.StatusOK || e.blobs.Len() != 1 {
		t.Fatalf("create for collection delete status = %d blobs = %d", status, e.blobs.Len())
	}
	if status, _ := e.do(http.MethodDelete, "/api/collections/documents", su, nil); status != http.StatusNoContent {
		t.Fatalf("delete collection status = %d", status)
	}
	if e.blobs.Len() != 0 {
		t.Fatalf("blobs after collection delete = %d, want 0", e.blobs.Len())
	}
}

func TestRemovingFileFieldDeletesObjects(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	col := e.createFileCollection(su)
	colID, _ := col["id"].(string)
	status, rec := e.doMultipart(http.MethodPost, "/api/collections/documents/records", "", map[string][]string{"title": {"Schema"}}, []multipartFile{
		{Field: "avatar", Name: "old.txt", Data: []byte("old")},
		{Field: "photos", Name: "p.txt", Data: []byte("photo")},
	})
	if status != http.StatusOK || e.blobs.Len() != 2 {
		t.Fatalf("create file record = %d blobs=%d", status, e.blobs.Len())
	}
	recID, _ := rec["id"].(string)
	avatar := fileFieldNames(rec, "avatar")[0]
	status, out := e.do(http.MethodPatch, "/api/collections/documents", su, map[string]any{
		"fields": []any{
			map[string]any{"name": "title", "type": "text", "required": true},
			map[string]any{"name": "photo", "type": "file", "maxSelect": 1, "maxSize": 1024},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("remove file fields = %d %v", status, out)
	}
	if e.blobs.Len() != 0 {
		t.Fatalf("removed file fields left %d objects", e.blobs.Len())
	}
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+recID+"/"+avatar, ""); status != http.StatusNotFound {
		t.Fatalf("removed field file status = %d, want 404", status)
	}
}
