package api_test

import (
	"bytes"
	"net/http"
	"testing"
)

func TestFileUploadDownloadValidation(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	col := e.createFileCollection(su)
	colID, _ := col["id"].(string)
	recPath := "/api/collections/documents/records"

	status, rec := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"Hello"}}, []multipartFile{
		{Field: "avatar", Name: "hello.txt", Data: []byte("hello world")},
		{Field: "photos", Name: "one.txt", Data: []byte("one")},
		{Field: "photos", Name: "two.txt", Data: []byte("two")},
	})
	if status != http.StatusOK {
		t.Fatalf("multipart create = %d %v", status, rec)
	}
	recID, _ := rec["id"].(string)
	avatar := fileFieldNames(rec, "avatar")
	photos := fileFieldNames(rec, "photos")
	if len(avatar) != 1 || len(photos) != 2 || e.blobs.Len() != 3 {
		t.Fatalf("stored files avatar=%v photos=%v blobs=%d", avatar, photos, e.blobs.Len())
	}

	status, header, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+avatar[0], "")
	if status != http.StatusOK || string(data) != "hello world" {
		t.Fatalf("download avatar = %d %q", status, data)
	}
	if header.Get("Content-Type") != "text/plain" {
		t.Fatalf("download content-type = %q", header.Get("Content-Type"))
	}
	if header.Get("Content-Length") != "11" {
		t.Fatalf("download content-length = %q", header.Get("Content-Length"))
	}
	if len(header.Get("Content-Disposition")) < 6 || header.Get("Content-Disposition")[:6] != "inline" {
		t.Fatalf("download disposition = %q", header.Get("Content-Disposition"))
	}
	status, header, _ = e.getFile("/api/files/"+colID+"/"+recID+"/"+avatar[0]+"?download=1", "")
	if status != http.StatusOK || len(header.Get("Content-Disposition")) < 10 || header.Get("Content-Disposition")[:10] != "attachment" {
		t.Fatalf("download attachment = %d %q", status, header.Get("Content-Disposition"))
	}

	status, out := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"TooMany"}}, []multipartFile{
		{Field: "photos", Name: "1.txt", Data: []byte("1")},
		{Field: "photos", Name: "2.txt", Data: []byte("2")},
		{Field: "photos", Name: "3.txt", Data: []byte("3")},
		{Field: "photos", Name: "4.txt", Data: []byte("4")},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("too many files status = %d %v", status, out)
	}
	status, out = e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"TooBig"}}, []multipartFile{
		{Field: "avatar", Name: "big.txt", Data: bytes.Repeat([]byte("a"), 1025)},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("too large file status = %d %v", status, out)
	}
	status, out = e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"BadMime"}}, []multipartFile{
		{Field: "avatar", Name: "doc.pdf", Data: []byte("%PDF-1.4 fake pdf")},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("unsupported mime status = %d %v", status, out)
	}
	status, out = e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"BadField"}}, []multipartFile{
		{Field: "title", Name: "x.txt", Data: []byte("x")},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("file on text field status = %d %v", status, out)
	}
	if e.blobs.Len() != 3 {
		t.Fatalf("failed uploads leaked blobs: %d", e.blobs.Len())
	}

	status, other := e.doMultipart(http.MethodPost, recPath, "", map[string][]string{"title": {"Other"}}, []multipartFile{
		{Field: "avatar", Name: "other.txt", Data: []byte("other")},
	})
	if status != http.StatusOK {
		t.Fatalf("second create = %d %v", status, other)
	}
	otherID, _ := other["id"].(string)
	otherAvatar := fileFieldNames(other, "avatar")[0]
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+otherID+"/"+avatar[0], ""); status != http.StatusNotFound {
		t.Fatalf("cross-record file status = %d, want 404", status)
	}
	if status, _, _ := e.getFile("/api/files/"+colID+"/"+recID+"/"+otherAvatar, ""); status != http.StatusNotFound {
		t.Fatalf("cross-record file status = %d, want 404", status)
	}
}
