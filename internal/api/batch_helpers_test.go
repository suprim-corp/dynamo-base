package api_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"
)

// doBatch posts a JSON batch and returns the status with the raw decoded body
// (an array on success, an error object on failure).
func (e *testEnv) doBatch(token string, requests []map[string]any) (int, any) {
	e.t.Helper()
	body, err := json.Marshal(map[string]any{"requests": requests})
	if err != nil {
		e.t.Fatalf("marshal batch: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, e.base+"/api/batch", bytes.NewReader(body))
	if err != nil {
		e.t.Fatalf("new batch request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return e.sendBatch(req, token)
}

// doBatchMultipart posts a batch the way the PocketBase SDK does: requests
// under @jsonPayload and files under requests.N.field.
func (e *testEnv) doBatchMultipart(token string, requests []map[string]any, files map[string]multipartFile) (int, any) {
	e.t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	payload, err := json.Marshal(map[string]any{"requests": requests})
	if err != nil {
		e.t.Fatalf("marshal batch: %v", err)
	}
	if err := writer.WriteField("@jsonPayload", string(payload)); err != nil {
		e.t.Fatalf("write payload: %v", err)
	}
	for key, file := range files {
		part, err := writer.CreateFormFile(key, file.Name)
		if err != nil {
			e.t.Fatalf("create form file: %v", err)
		}
		if _, err := part.Write(file.Data); err != nil {
			e.t.Fatalf("write form file: %v", err)
		}
	}
	if err := writer.Close(); err != nil {
		e.t.Fatalf("close multipart: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, e.base+"/api/batch", &body)
	if err != nil {
		e.t.Fatalf("new batch request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return e.sendBatch(req, token)
}

func (e *testEnv) sendBatch(req *http.Request, token string) (int, any) {
	e.t.Helper()
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("POST /api/batch: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read batch response: %v", err)
	}
	var out any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		e.t.Fatalf("decode batch response (status %d, body %q): %v", resp.StatusCode, raw, err)
	}
	return resp.StatusCode, out
}

func (e *testEnv) enableBatch(token string, extra map[string]any) {
	e.t.Helper()
	batch := map[string]any{"enabled": true}
	for k, v := range extra {
		batch[k] = v
	}
	if status, out := e.do("PATCH", "/api/settings", token, map[string]any{"batch": batch}); status != http.StatusOK {
		e.t.Fatalf("enable batch = %d %v", status, out)
	}
}

func (e *testEnv) createBatchCollection(token, name string, fields []any, rules map[string]any) map[string]any {
	e.t.Helper()
	body := map[string]any{
		"name": name, "type": "base", "fields": fields,
		"listRule": "", "viewRule": "", "createRule": "", "updateRule": "", "deleteRule": "",
	}
	for k, v := range rules {
		body[k] = v
	}
	status, col := e.do("POST", "/api/collections", token, body)
	if status != http.StatusOK {
		e.t.Fatalf("create collection %s = %d %v", name, status, col)
	}
	return col
}

func (e *testEnv) countRecords(collection string) int {
	e.t.Helper()
	status, out := e.do("GET", "/api/collections/"+collection+"/records?perPage=500", e.loginSuperuser(), nil)
	if status != http.StatusOK {
		e.t.Fatalf("list %s = %d %v", collection, status, out)
	}
	items, _ := out["items"].([]any)
	return len(items)
}

// batchFailure returns the index and response status of a failed batch.
func batchFailure(t *testing.T, out any) (string, json.Number) {
	t.Helper()
	body, _ := out.(map[string]any)
	data, _ := body["data"].(map[string]any)
	reqs, _ := data["requests"].(map[string]any)
	for index, raw := range reqs {
		item, _ := raw.(map[string]any)
		resp, _ := item["response"].(map[string]any)
		status, _ := resp["status"].(json.Number)
		return index, status
	}
	t.Fatalf("batch failure without data.requests: %v", out)
	return "", ""
}

func recordsURL(collection string) string {
	return fmt.Sprintf("/api/collections/%s/records", collection)
}
