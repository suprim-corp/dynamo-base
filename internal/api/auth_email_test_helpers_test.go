package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

type emailAPIEnv struct {
	*testEnv
	mail *mailer.Memory
	now  time.Time
}

func newEmailAPIEnv(t *testing.T, policy core.AuthPolicy) *emailAPIEnv {
	t.Helper()
	base := newEnv(t)
	mail := mailer.NewMemory()
	base.app.SetMailer(mail)
	base.app.SetAppInfo("API Mail", "https://api-mail.test")
	env := &emailAPIEnv{
		testEnv: base,
		mail:    mail,
		now:     time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC),
	}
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
	base.app.SetAuthPolicy(policy)
	return env
}

func (e *emailAPIEnv) advance(d time.Duration) {
	e.now = e.now.Add(d)
}

func (e *emailAPIEnv) setupEmailUsers(t *testing.T) (suToken string, uid string) {
	t.Helper()
	suToken = e.loginSuperuser()
	status, col := e.do("POST", "/api/collections", suToken, map[string]any{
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
	if status != http.StatusOK {
		t.Fatalf("create email_users = %d %v", status, col)
	}
	status, rec := e.do("POST", "/api/collections/email_users/records", "", map[string]any{
		"email":           "api-user@example.com",
		"password":        "api-user-pass-1",
		"passwordConfirm": "api-user-pass-1",
		"name":            "API User",
	})
	if status != http.StatusOK {
		t.Fatalf("signup api-user = %d %v", status, rec)
	}
	uid, _ = rec["id"].(string)
	if uid == "" {
		t.Fatalf("signup returned no id: %v", rec)
	}
	return suToken, uid
}

func extractAPIMailToken(t *testing.T, body, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(line), prefix); ok {
			token := strings.TrimSpace(value)
			if token != "" {
				return token
			}
		}
	}
	t.Fatalf("token prefix %q not found in body:\n%s", prefix, body)
	return ""
}

func (e *emailAPIEnv) lastMail(t *testing.T) mailer.Message {
	t.Helper()
	msgs := e.mail.Messages()
	if len(msgs) == 0 {
		t.Fatal("expected mail message")
	}
	return msgs[len(msgs)-1]
}
