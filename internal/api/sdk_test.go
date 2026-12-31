package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

type fileMailer struct {
	dir string
	mu  sync.Mutex
	seq int
}

func (m *fileMailer) Send(ctx context.Context, msg mailer.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	m.seq++
	name := filepath.Join(m.dir, fmt.Sprintf("%06d.json", m.seq))
	m.mu.Unlock()
	data, err := json.Marshal(map[string]any{
		"to":      msg.To,
		"subject": msg.Subject,
		"text":    msg.TextBody,
	})
	if err != nil {
		return err
	}
	return os.WriteFile(name, data, 0o600)
}

// TestPocketBaseSDK runs the official PocketBase JS SDK end to end against the
// HTTP API: auth, collections, records, filters, pagination and API rules.
func TestPocketBaseSDK(t *testing.T) {
	env := newEnv(t)
	mailDir := t.TempDir()
	env.app.SetMailer(&fileMailer{dir: mailDir})
	env.app.SetTOTPKey([]byte("0123456789abcdef0123456789abcdef"))
	env.app.SetOTPPepper([]byte("0123456789abcdef0123456789abcdef"))
	mockOAuth2 := newMockOAuth2Provider(t)
	env.app.SetOAuth2SecretResolver(func(name string) string {
		if name == "POCKETBASE_OAUTH2_MOCK_SECRET" {
			return mockOAuth2ClientSecret
		}
		return ""
	})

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
		"POCKETBASE_MAIL_DIR="+mailDir,
		"POCKETBASE_OAUTH2_MOCK_URL="+mockOAuth2.URL(),
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PocketBase JS SDK test failed (%v):\n%s", err, out)
	}
	t.Logf("PocketBase JS SDK output:\n%s", out)
}
