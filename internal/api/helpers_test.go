package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/api"
	"github.com/suprim-corp/dynamo-base/internal/blobstore"
	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/realtime"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

type testEnv struct {
	t      *testing.T
	app    *core.App
	server *api.Server
	base   string
	blobs  *blobstore.Memory
}

func newEnv(t *testing.T) *testEnv {
	t.Helper()
	return newEnvWithConfig(t, api.Config{})
}

func newEnvWithConfig(t *testing.T, cfg api.Config) *testEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	d := testdynamo.New(t, "dynamo_base_api")
	app := core.New(d)
	blobs := blobstore.NewMemory()
	app.SetBlobStore(blobs)
	consumer, err := realtime.NewConsumer(ctx, d, app.PublishRecordChange,
		realtime.WithPollInterval(25*time.Millisecond))
	if err != nil {
		cancel()
		t.Fatalf("NewConsumer: %v", err)
	}
	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		_ = consumer.Run(ctx)
	}()
	handler, err := api.NewWithConfig(app, cfg)
	if err != nil {
		cancel()
		t.Fatalf("NewWithConfig: %v", err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(func() {
		srv.Close()
		handler.Close()
		cancel()
		<-consumerDone
	})
	return &testEnv{t: t, app: app, server: handler, base: srv.URL, blobs: blobs}
}

func (e *testEnv) do(method, path, token string, body any) (int, map[string]any) {
	e.t.Helper()

	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.base+path, reader)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	req.Header.Set("Content-Type", "application/json")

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

// loginSuperuser bootstraps a superuser and returns its auth token.
func (e *testEnv) loginSuperuser() string {
	e.t.Helper()
	email := "admin@example.com"
	password := "super-secret-1"
	if _, err := e.app.UpsertSuperuser(context.Background(), email, password); err != nil {
		e.t.Fatalf("UpsertSuperuser: %v", err)
	}
	status, out := e.do("POST", "/api/collections/_superusers/auth-with-password", "", map[string]any{
		"identity": email,
		"password": password,
	})
	if status != http.StatusOK {
		e.t.Fatalf("superuser auth status = %d, body = %v", status, out)
	}
	token, _ := out["token"].(string)
	if token == "" {
		e.t.Fatalf("superuser auth returned no token: %v", out)
	}
	rec, _ := out["record"].(map[string]any)
	if rec["email"] != email {
		e.t.Fatalf("superuser auth record email = %v", rec["email"])
	}
	return token
}
