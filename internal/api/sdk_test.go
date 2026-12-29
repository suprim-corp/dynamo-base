package api_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestPocketBaseSDK runs the official PocketBase JS SDK end to end against the
// HTTP API: auth, collections, records, filters, pagination and API rules.
func TestPocketBaseSDK(t *testing.T) {
	env := newEnv(t)

	const superuserEmail = "sdk-admin@example.com"
	const superuserPassword = "sdk-admin-password"
	if _, err := env.app.UpsertSuperuser(context.Background(), superuserEmail, superuserPassword); err != nil {
		t.Fatalf("UpsertSuperuser: %v", err)
	}

	scriptPath, err := filepath.Abs(filepath.Join("..", "..", "tests", "sdk", "run.mjs"))
	if err != nil {
		t.Fatalf("resolve script path: %v", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(scriptPath), "node_modules", "pocketbase")); err != nil {
		t.Skip("pocketbase JS SDK not installed; run `cd tests/sdk && bun install`")
	}

	var runtimeBin string
	for _, name := range []string{"bun", "node"} {
		if p, err := exec.LookPath(name); err == nil {
			runtimeBin = p
			break
		}
	}
	if runtimeBin == "" {
		t.Skip("neither bun nor node is installed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, runtimeBin, scriptPath)
	cmd.Env = append(os.Environ(),
		"DYNAMO_BASE_URL="+env.base,
		"POCKETBASE_SUPERUSER_EMAIL="+superuserEmail,
		"POCKETBASE_SUPERUSER_PASSWORD="+superuserPassword,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PocketBase JS SDK test failed (%v):\n%s", err, out)
	}
	t.Logf("PocketBase JS SDK output:\n%s", out)
}
