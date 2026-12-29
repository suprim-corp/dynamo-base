package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
)

type multipartFile struct {
	Field       string
	Name        string
	ContentType string
	Data        []byte
}

func (e *testEnv) doMultipart(method, path, token string, fields map[string][]string, files []multipartFile) (int, map[string]any) {
	e.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, values := range fields {
		for _, value := range values {
			if err := writer.WriteField(key, value); err != nil {
				e.t.Fatalf("write multipart field %q: %v", key, err)
			}
		}
	}
	for _, file := range files {
		part, err := writer.CreateFormFile(file.Field, file.Name)
		if err != nil {
			e.t.Fatalf("create form file %q: %v", file.Field, err)
		}
		if _, err := part.Write(file.Data); err != nil {
			e.t.Fatalf("write form file %q: %v", file.Field, err)
		}
	}
	if err := writer.Close(); err != nil {
		e.t.Fatalf("close multipart writer: %v", err)
	}
	req, err := http.NewRequest(method, e.base+path, &body)
	if err != nil {
		e.t.Fatalf("new multipart request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, out
	}
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		b, _ := io.ReadAll(resp.Body)
		e.t.Fatalf("%s %s: decode response (status %d, body %q): %v", method, path, resp.StatusCode, b, err)
	}
	return resp.StatusCode, out
}

func (e *testEnv) getFile(path, token string) (int, http.Header, []byte) {
	e.t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.base+path, nil)
	if err != nil {
		e.t.Fatalf("new file request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read file response: %v", err)
	}
	return resp.StatusCode, resp.Header, data
}

func fileFieldNames(rec map[string]any, field string) []string {
	raw, ok := rec[field]
	if !ok || raw == nil {
		return nil
	}
	switch value := raw.(type) {
	case string:
		if value == "" {
			return nil
		}
		return []string{value}
	case []any:
		out := make([]string, 0, len(value))
		for _, item := range value {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func (e *testEnv) createFileCollection(token string, extraFields ...map[string]any) map[string]any {
	e.t.Helper()
	fields := []any{
		map[string]any{"name": "title", "type": "text", "required": true},
		map[string]any{"name": "avatar", "type": "file", "maxSelect": 1, "maxSize": 1024, "mimeTypes": []any{"text/plain", "image/png"}},
		map[string]any{"name": "photos", "type": "file", "maxSelect": 3, "maxSize": 1024},
	}
	for _, field := range extraFields {
		fields = append(fields, field)
	}
	status, col := e.do("POST", "/api/collections", token, map[string]any{
		"name":       "documents",
		"type":       "base",
		"fields":     fields,
		"listRule":   "",
		"viewRule":   "",
		"createRule": "",
		"updateRule": "",
		"deleteRule": "",
	})
	if status != http.StatusOK {
		e.t.Fatalf("create file collection = %d %v", status, col)
	}
	return col
}
