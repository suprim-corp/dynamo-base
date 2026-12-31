package api_test

import (
	"net/http"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestEmailChangeAPI(t *testing.T) {
	env := newEmailAPIEnv(t, core.AuthPolicy{})
	_, uid := env.setupEmailUsers(t)
	status, login := env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "api-user@example.com",
		"password": "api-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, login)
	}
	token, _ := login["token"].(string)

	status, _ = env.do("POST", "/api/collections/email_users/request-email-change", "", map[string]any{
		"newEmail": "new-api-user@example.com",
	})
	if status != http.StatusForbidden {
		t.Fatalf("anonymous request-email-change = %d, want 403", status)
	}
	status, body := env.do("POST", "/api/collections/email_users/request-email-change", token, map[string]any{
		"newEmail": "new-api-user@example.com",
	})
	if status != http.StatusNoContent {
		t.Fatalf("request-email-change = %d %v, want 204", status, body)
	}
	msg := env.lastMail(t)
	if len(msg.To) != 1 || msg.To[0] != "new-api-user@example.com" {
		t.Fatalf("email change recipient = %v", msg.To)
	}
	changeToken := extractAPIMailToken(t, msg.TextBody, "Confirmation token:")
	for _, bad := range []string{"", "wrong-password"} {
		status, body = env.do("POST", "/api/collections/email_users/confirm-email-change", "", map[string]any{
			"token":    changeToken,
			"password": bad,
		})
		if status != http.StatusBadRequest {
			t.Fatalf("confirm with password %q = %d %v, want 400", bad, status, body)
		}
	}
	status, body = env.do("POST", "/api/collections/email_users/confirm-email-change", "", map[string]any{
		"token":    changeToken,
		"password": "api-user-pass-1",
	})
	if status != http.StatusNoContent {
		t.Fatalf("confirm-email-change = %d %v, want 204", status, body)
	}
	status, rec := env.do("PATCH", "/api/collections/email_users/records/"+uid, token, map[string]any{"name": "Old Token"})
	if status != http.StatusNotFound {
		t.Fatalf("old token update record = %d, want 404 (%v)", status, rec)
	}
	status, _ = env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "api-user@example.com",
		"password": "api-user-pass-1",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("old email login = %d, want 400", status)
	}
	status, login2 := env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "new-api-user@example.com",
		"password": "api-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("new email login = %d %v", status, login2)
	}
	status, _ = env.do("POST", "/api/collections/email_users/confirm-email-change", "", map[string]any{
		"token":    changeToken,
		"password": "api-user-pass-1",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("reused confirm-email-change = %d, want 400", status)
	}
	status, body = env.do("POST", "/api/collections/email_users/request-email-change", login2["token"].(string), map[string]any{
		"newEmail": "second-change@example.com",
	})
	if status != http.StatusNoContent {
		t.Fatalf("second request-email-change = %d %v, want 204", status, body)
	}
}

func TestEmailRequestRateLimitAndMailerMissingAPI(t *testing.T) {
	env := newEmailAPIEnv(t, core.AuthPolicy{MaxRequestsPerMinute: 2})
	env.setupEmailUsers(t)
	for i, email := range []string{"one@example.com", "two@example.com"} {
		status, body := env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
			"email": email,
		})
		if status != http.StatusNoContent {
			t.Fatalf("rate request %d = %d %v, want 204", i+1, status, body)
		}
	}
	status, body := env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "three@example.com",
	})
	if status != http.StatusTooManyRequests {
		t.Fatalf("rate limited request = %d %v, want 429", status, body)
	}

	noMail := newEnv(t)
	su := noMail.loginSuperuser()
	status, _ = noMail.do("POST", "/api/collections", su, map[string]any{
		"name": "email_users", "type": "auth", "fields": []any{},
		"createRule": "",
	})
	if status != http.StatusOK {
		t.Fatalf("create collection without mailer = %d", status)
	}
	status, _ = noMail.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "nobody@example.com",
	})
	if status != http.StatusServiceUnavailable {
		t.Fatalf("request-verification without mailer = %d, want 503", status)
	}
}
