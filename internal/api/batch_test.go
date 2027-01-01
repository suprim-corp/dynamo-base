package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

var batchPostFields = []any{
	map[string]any{"name": "title", "type": "text", "required": true},
	map[string]any{"name": "views", "type": "number"},
}

func TestBatchDisabledByDefault(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.createBatchCollection(token, "posts", batchPostFields, nil)

	status, _ := e.doBatch(token, []map[string]any{
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"title": "a"}},
	})
	if status != http.StatusForbidden {
		t.Fatalf("disabled batch status = %d, want 403", status)
	}
	if n := e.countRecords("posts"); n != 0 {
		t.Fatalf("disabled batch stored %d records", n)
	}
}

func TestBatchCommitsMixedRequestsAtomically(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, nil)
	e.createBatchCollection(token, "posts", batchPostFields, nil)
	_, keep := e.do("POST", recordsURL("posts"), token, map[string]any{"title": "keep"})
	_, drop := e.do("POST", recordsURL("posts"), token, map[string]any{"title": "drop"})

	status, out := e.doBatch(token, []map[string]any{
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"id": "batchnew0000001", "title": "new"}},
		// Updates the record created by the first request in the same batch.
		{"method": "PATCH", "url": recordsURL("posts") + "/batchnew0000001", "body": map[string]any{"views": 7}},
		{"method": "PATCH", "url": recordsURL("posts") + "/" + keep["id"].(string), "body": map[string]any{"title": "kept"}},
		{"method": "DELETE", "url": recordsURL("posts") + "/" + drop["id"].(string)},
		{"method": "PUT", "url": recordsURL("posts") + "?fields=id,title", "body": map[string]any{"id": "batchups0000001", "title": "upserted"}},
	})
	if status != http.StatusOK {
		t.Fatalf("batch = %d %v", status, out)
	}
	results, _ := out.([]any)
	if len(results) != 5 {
		t.Fatalf("results = %v", out)
	}
	wantStatus := []string{"200", "200", "200", "204", "200"}
	for i, raw := range results {
		res := raw.(map[string]any)
		if res["status"].(json.Number).String() != wantStatus[i] {
			t.Fatalf("result %d status = %v, want %s", i, res["status"], wantStatus[i])
		}
	}
	second := results[1].(map[string]any)["body"].(map[string]any)
	if second["views"] != json.Number("7") || second["title"] != "new" {
		t.Fatalf("update of batch-created record = %v", second)
	}
	upsert := results[4].(map[string]any)["body"].(map[string]any)
	if _, hasViews := upsert["views"]; hasViews || upsert["title"] != "upserted" {
		t.Fatalf("fields projection on upsert = %v", upsert)
	}

	if _, rec := e.do("GET", recordsURL("posts")+"/batchnew0000001", token, nil); rec["views"] != json.Number("7") {
		t.Fatalf("stored batch-created record = %v", rec)
	}
	if _, rec := e.do("GET", recordsURL("posts")+"/"+keep["id"].(string), token, nil); rec["title"] != "kept" {
		t.Fatalf("stored update = %v", rec)
	}
	if status, _ := e.do("GET", recordsURL("posts")+"/"+drop["id"].(string), token, nil); status != http.StatusNotFound {
		t.Fatalf("deleted record status = %d", status)
	}
	if n := e.countRecords("posts"); n != 3 {
		t.Fatalf("records = %d, want 3", n)
	}
}

func TestBatchFailureStoresNothing(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, nil)
	e.createBatchCollection(token, "posts", batchPostFields, nil)
	_, existing := e.do("POST", recordsURL("posts"), token, map[string]any{"title": "original"})
	id := existing["id"].(string)

	status, out := e.doBatch(token, []map[string]any{
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"title": "first"}},
		{"method": "PATCH", "url": recordsURL("posts") + "/" + id, "body": map[string]any{"title": "changed"}},
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"views": 1}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("failing batch = %d %v", status, out)
	}
	index, respStatus := batchFailure(t, out)
	if index != "2" || respStatus != "400" {
		t.Fatalf("failure = request %s status %s, want request 2 status 400: %v", index, respStatus, out)
	}
	if n := e.countRecords("posts"); n != 1 {
		t.Fatalf("records after failed batch = %d, want 1", n)
	}
	if _, rec := e.do("GET", recordsURL("posts")+"/"+id, token, nil); rec["title"] != "original" {
		t.Fatalf("record changed by failed batch: %v", rec)
	}
}

func TestBatchRejectsDuplicateIDInBatch(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, nil)
	e.createBatchCollection(token, "posts", batchPostFields, nil)

	status, out := e.doBatch(token, []map[string]any{
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"id": "duplicate000001", "title": "a"}},
		{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"id": "duplicate000001", "title": "b"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("duplicate id batch = %d %v", status, out)
	}
	if index, _ := batchFailure(t, out); index != "1" {
		t.Fatalf("failed request = %s, want 1", index)
	}
	if n := e.countRecords("posts"); n != 0 {
		t.Fatalf("records = %d, want 0", n)
	}
}

func TestBatchEvaluatesRulesPerRequest(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, nil)
	e.createBatchCollection(token, "open", batchPostFields, nil)
	e.createBatchCollection(token, "locked", batchPostFields, map[string]any{"createRule": nil})

	status, out := e.doBatch("", []map[string]any{
		{"method": "POST", "url": recordsURL("open"), "body": map[string]any{"title": "guest"}},
		{"method": "POST", "url": recordsURL("locked"), "body": map[string]any{"title": "guest"}},
	})
	if status != http.StatusBadRequest {
		t.Fatalf("guest batch = %d %v", status, out)
	}
	if index, respStatus := batchFailure(t, out); index != "1" || respStatus != "403" {
		t.Fatalf("failure = request %s status %s, want request 1 status 403", index, respStatus)
	}
	if n := e.countRecords("open"); n != 0 {
		t.Fatalf("open records = %d, want 0", n)
	}
}

func TestBatchAcceptsMaxRequestsOfPlainCreates(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, map[string]any{"maxRequests": 99})
	e.createBatchCollection(token, "posts", batchPostFields, nil)

	reqs := make([]map[string]any, 99)
	for i := range reqs {
		reqs[i] = map[string]any{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"title": "x"}}
	}
	status, out := e.doBatch(token, reqs)
	if status != http.StatusOK {
		t.Fatalf("99 plain creates = %d %v, want 200", status, out)
	}
	if n := e.countRecords("posts"); n != 99 {
		t.Fatalf("records = %d, want 99", n)
	}
}

func TestBatchLimits(t *testing.T) {
	e := newEnv(t)
	token := e.loginSuperuser()
	e.enableBatch(token, map[string]any{"maxRequests": 60})
	if status, out := e.do("PATCH", "/api/settings", token, map[string]any{
		"batch": map[string]any{"maxRequests": 100},
	}); status != http.StatusBadRequest {
		t.Fatalf("maxRequests 100 = %d %v, want 400", status, out)
	}
	indexed := []any{
		map[string]any{"name": "title", "type": "text", "required": true, "indexed": true},
		map[string]any{"name": "views", "type": "number", "indexed": true},
	}
	e.createBatchCollection(token, "posts", indexed, nil)

	tooMany := make([]map[string]any, 61)
	for i := range tooMany {
		tooMany[i] = map[string]any{"method": "POST", "url": recordsURL("posts"), "body": map[string]any{"title": "x"}}
	}
	if status, out := e.doBatch(token, tooMany); status != http.StatusBadRequest {
		t.Fatalf("over maxRequests = %d %v", status, out)
	}

	// Each record needs 1 item plus 5 index entries, so 20 records exceed
	// the 100 DynamoDB actions of one transaction.
	large := tooMany[:20]
	status, out := e.doBatch(token, large)
	if status != http.StatusBadRequest {
		t.Fatalf("over action limit = %d %v", status, out)
	}
	body, _ := json.Marshal(out)
	if !strings.Contains(string(body), "batch_too_large") {
		t.Fatalf("over action limit body = %s", body)
	}
	if n := e.countRecords("posts"); n != 0 {
		t.Fatalf("records = %d, want 0", n)
	}

	if status, out := e.doBatch(token, []map[string]any{
		{"method": "GET", "url": recordsURL("posts")},
	}); status != http.StatusBadRequest {
		t.Fatalf("unknown action = %d %v", status, out)
	}
}
