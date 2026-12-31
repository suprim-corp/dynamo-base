package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/store"
	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

type emailTestEnv struct {
	app  *App
	st   *store.Dynamo
	col  map[string]any
	mail *mailer.Memory
	now  time.Time
}

func newEmailTestEnv(t *testing.T, policy AuthPolicy) *emailTestEnv {
	t.Helper()
	env := &emailTestEnv{
		st:   testdynamo.New(t, "dynamo_base_core_email"),
		mail: mailer.NewMemory(),
		now:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	env.app = New(env.st)
	env.app.SetMailer(env.mail)
	env.app.SetOTPPepper([]byte("0123456789abcdef0123456789abcdef"))
	env.app.SetAppInfo("MailTest", "https://mailtest.example")
	if policy.TokenTTL == 0 {
		policy.TokenTTL = time.Hour
	}
	if policy.RequestCooldown == 0 {
		policy.RequestCooldown = time.Minute
	}
	if policy.MaxRequestsPerMinute == 0 {
		policy.MaxRequestsPerMinute = 100
	}
	policy.Now = func() time.Time { return env.now }
	env.app.SetAuthPolicy(policy)
	col, err := env.app.CreateCollection(context.Background(), map[string]any{
		"name": "email_users",
		"type": "auth",
		"fields": []any{
			map[string]any{"name": "name", "type": "text"},
		},
		"listRule":   "",
		"viewRule":   "",
		"createRule": "",
		"updateRule": "id = @request.auth.id",
		"deleteRule": "id = @request.auth.id",
	})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	env.col = col
	return env
}

func (e *emailTestEnv) advance(d time.Duration) {
	e.now = e.now.Add(d)
}

func (e *emailTestEnv) signup(t *testing.T, email, password string) map[string]any {
	t.Helper()
	rec, err := e.app.CreateRecord(context.Background(), e.col, map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"name":            "User",
	}, nil, nil)
	if err != nil {
		t.Fatalf("signup %s: %v", email, err)
	}
	return rec
}

func (e *emailTestEnv) login(t *testing.T, email, password string) string {
	t.Helper()
	token, _, err := e.app.AuthWithPassword(context.Background(), e.col, email, password)
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	return token
}

func (e *emailTestEnv) latestMail(t *testing.T) mailer.Message {
	t.Helper()
	msgs := e.mail.Messages()
	if len(msgs) == 0 {
		t.Fatal("expected a mail message")
	}
	return msgs[len(msgs)-1]
}

func extractMailToken(t *testing.T, body, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			token := strings.TrimSpace(value)
			if token == "" {
				t.Fatalf("empty token after %q", prefix)
			}
			return token
		}
	}
	t.Fatalf("token prefix %q not found in mail body:\n%s", prefix, body)
	return ""
}

func assertValidationError(t *testing.T, err error, field string) {
	t.Helper()
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("err = %v, want *ValidationError", err)
	}
	if verr.Fields[field] == "" {
		t.Fatalf("validation fields = %v, want field %q", verr.Fields, field)
	}
}
