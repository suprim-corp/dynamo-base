package api_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/api"
)

func TestProtectedFileTokenAndViewRule(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	col := e.createFileCollection(su, map[string]any{
		"name": "secret", "type": "file", "maxSelect": 1, "maxSize": 1024, "protected": true,
	})
	colID, _ := col["id"].(string)
	recPath := "/api/collections/documents/records"

	status, rec := e.doMultipart(http.MethodPost, recPath, su, map[string][]string{"title": {"Private"}}, []multipartFile{
		{Field: "avatar", Name: "public.txt", Data: []byte("public")},
		{Field: "secret", Name: "secret.txt", Data: []byte("top secret")},
	})
	if status != http.StatusOK {
		t.Fatalf("private create = %d %v", status, rec)
	}
	recID, _ := rec["id"].(string)
	avatar := fileFieldNames(rec, "avatar")[0]
	secret := fileFieldNames(rec, "secret")[0]

	if status, _ := e.do(http.MethodPost, "/api/files/token", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauth file token status = %d, want 401", status)
	}
	status, tokenResp := e.do(http.MethodPost, "/api/files/token", su, nil)
	if status != http.StatusOK {
		t.Fatalf("file token status = %d, %v", status, tokenResp)
	}
	fileToken, _ := tokenResp["token"].(string)
	if fileToken == "" {
		t.Fatalf("missing file token: %v", tokenResp)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+secret, ""); status != http.StatusOK || string(data) != "top secret" {
		t.Fatalf("protected public-rule file without token = %d %q", status, data)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+secret+"?token=invalid", ""); status != http.StatusOK || string(data) != "top secret" {
		t.Fatalf("protected public-rule file bad token = %d %q", status, data)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+secret+"?token="+fileToken, ""); status != http.StatusOK || string(data) != "top secret" {
		t.Fatalf("protected file with token = %d %q", status, data)
	}
	if status, _, data := e.getFile("/api/files/"+colID+"/"+recID+"/"+avatar, ""); status != http.StatusOK || string(data) != "public" {
		t.Fatalf("public file = %d %q", status, data)
	}

	status, privateCol := e.do("POST", "/api/collections", su, map[string]any{
		"name": "private_docs",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "attachment", "type": "file", "maxSelect": 1, "maxSize": 1024},
		},
		"viewRule": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("private collection create = %d %v", status, privateCol)
	}
	privateColID, _ := privateCol["id"].(string)
	status, publicRec := e.doMultipart(http.MethodPost, "/api/collections/private_docs/records", su, map[string][]string{"title": {"PublicFile"}}, []multipartFile{
		{Field: "attachment", Name: "public.txt", Data: []byte("public")},
	})
	if status != http.StatusOK {
		t.Fatalf("public file record create = %d %v", status, publicRec)
	}
	publicID, _ := publicRec["id"].(string)
	attachment := fileFieldNames(publicRec, "attachment")[0]
	if status, _, data := e.getFile("/api/files/"+privateColID+"/"+publicID+"/"+attachment, ""); status != http.StatusOK || string(data) != "public" {
		t.Fatalf("non-protected file public URL = %d %q", status, data)
	}

	status, protectedCol := e.do("POST", "/api/collections", su, map[string]any{
		"name": "protected_only",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "attachment", "type": "file", "maxSelect": 1, "maxSize": 1024, "protected": true},
		},
		"viewRule": nil,
	})
	if status != http.StatusOK {
		t.Fatalf("protected collection create = %d %v", status, protectedCol)
	}
	protectedColID, _ := protectedCol["id"].(string)
	status, protectedRec := e.doMultipart(http.MethodPost, "/api/collections/protected_only/records", su, map[string][]string{"title": {"Protected"}}, []multipartFile{
		{Field: "attachment", Name: "private.txt", Data: []byte("private")},
	})
	if status != http.StatusOK {
		t.Fatalf("protected record create = %d %v", status, protectedRec)
	}
	protectedID, _ := protectedRec["id"].(string)
	protectedFile := fileFieldNames(protectedRec, "attachment")[0]
	if status, _, _ := e.getFile("/api/files/"+protectedColID+"/"+protectedID+"/"+protectedFile, ""); status != http.StatusNotFound {
		t.Fatalf("guest protected private file status = %d, want 404", status)
	}
	if status, _, _ := e.getFile("/api/files/"+protectedColID+"/"+protectedID+"/"+protectedFile+"?token=invalid", ""); status != http.StatusNotFound {
		t.Fatalf("bad-token protected private file status = %d, want 404", status)
	}
	if status, _, data := e.getFile("/api/files/"+protectedColID+"/"+protectedID+"/"+protectedFile+"?token="+fileToken, ""); status != http.StatusOK || string(data) != "private" {
		t.Fatalf("token protected private file = %d %q", status, data)
	}
}

func TestFileFieldSchemaValidation(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	cases := []map[string]any{
		{"name": "bad", "type": "file", "maxSelect": -1},
		{"name": "bad", "type": "file", "maxSize": -1},
		{"name": "bad", "type": "file", "mimeTypes": "not-an-array"},
		{"name": "bad", "type": "file", "mimeTypes": []any{"bad"}},
		{"name": "bad", "type": "file", "thumbs": []any{"0x0"}},
		{"name": "bad", "type": "file", "indexed": true},
	}
	for i, field := range cases {
		status, out := e.do("POST", "/api/collections", su, map[string]any{
			"name":   "bad_files",
			"type":   "base",
			"fields": []any{field},
		})
		if status != http.StatusBadRequest {
			t.Fatalf("case %d: invalid file schema status = %d %v", i, status, out)
		}
	}
}

func TestMultipartUploadRespectsBodyLimit(t *testing.T) {
	e := newEnvWithConfig(t, api.Config{MaxUploadBodyBytes: 64})
	su := e.loginSuperuser()
	e.do("POST", "/api/collections", su, map[string]any{
		"name": "limited",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "attachment", "type": "file", "maxSelect": 1, "maxSize": 4096},
		},
		"createRule": "",
	})
	status, out := e.doMultipart(http.MethodPost, "/api/collections/limited/records", "", map[string][]string{"title": {"Big"}}, []multipartFile{
		{Field: "attachment", Name: "big.txt", Data: bytes.Repeat([]byte("x"), 200)},
	})
	if status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized multipart status = %d %v, want 413", status, out)
	}
}

func TestFileStorageDisabledReturns503(t *testing.T) {
	e := newEnv(t)
	su := e.loginSuperuser()
	e.createFileCollection(su)
	e.app.SetBlobStore(nil)
	status, out := e.doMultipart(http.MethodPost, "/api/collections/documents/records", "", map[string][]string{"title": {"NoStorage"}}, []multipartFile{
		{Field: "avatar", Name: "x.txt", Data: []byte("x")},
	})
	if status != http.StatusServiceUnavailable {
		t.Fatalf("disabled file storage status = %d %v, want 503", status, out)
	}
	status, out = e.do(http.MethodPost, "/api/collections/documents/records", "", map[string]any{
		"title": "Plain", "avatar": "injected.txt",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("plain filename create status = %d %v, want 400", status, out)
	}
}

func TestMultipartChunkedBodyLimit(t *testing.T) {
	e := newEnvWithConfig(t, api.Config{MaxUploadBodyBytes: 128})
	su := e.loginSuperuser()
	e.do("POST", "/api/collections", su, map[string]any{
		"name": "chunked_limit",
		"type": "base",
		"fields": []any{
			map[string]any{"name": "title", "type": "text"},
			map[string]any{"name": "attachment", "type": "file", "maxSelect": 1, "maxSize": 4096},
		},
		"createRule": "",
	})
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("title", "Chunked")
	part, _ := writer.CreateFormFile("attachment", "big.txt")
	_, _ = part.Write(bytes.Repeat([]byte("x"), 300))
	_ = writer.Close()
	req, err := http.NewRequest(http.MethodPost, e.base+"/api/collections/chunked_limit/records", io.NopCloser(&body))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = -1
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked multipart status = %d, want 413", resp.StatusCode)
	}
}
