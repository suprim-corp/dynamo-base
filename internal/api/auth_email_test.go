package api_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestEmailVerificationAPI(t *testing.T) {
	env := newEmailAPIEnv(t, core.AuthPolicy{})
	su, uid := env.setupEmailUsers(t)

	status, _ := env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "nobody@example.com",
	})
	if status != http.StatusNoContent {
		t.Fatalf("unknown request-verification = %d, want 204", status)
	}
	if len(env.mail.Messages()) != 0 {
		t.Fatal("unknown email must not send mail")
	}

	status, _ = env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "api-user@example.com",
	})
	if status != http.StatusNoContent {
		t.Fatalf("request-verification = %d, want 204", status)
	}
	msg := env.lastMail(t)
	if len(msg.To) != 1 || msg.To[0] != "api-user@example.com" {
		t.Fatalf("verification recipient = %v", msg.To)
	}
	token := extractAPIMailToken(t, msg.TextBody, "Verification token:")

	status, _ = env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "api-user@example.com",
	})
	if status != http.StatusNoContent || len(env.mail.Messages()) != 1 {
		t.Fatalf("cooldown status=%d mails=%d", status, len(env.mail.Messages()))
	}

	env.advance(time.Minute + time.Second)
	status, _ = env.do("POST", "/api/collections/email_users/request-verification", "", map[string]any{
		"email": "api-user@example.com",
	})
	if status != http.StatusNoContent || len(env.mail.Messages()) != 2 {
		t.Fatalf("resend status=%d mails=%d", status, len(env.mail.Messages()))
	}
	token2 := extractAPIMailToken(t, env.lastMail(t).TextBody, "Verification token:")

	status, body := env.do("POST", "/api/collections/email_users/confirm-verification", "", map[string]any{
		"token": token,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("superseded confirm-verification = %d %v, want 400", status, body)
	}
	data, _ := body["data"].(map[string]any)
	tokenErr, _ := data["token"].(map[string]any)
	if tokenErr["code"] != "validation_invalid_token" {
		t.Fatalf("token error = %v", body)
	}

	status, body = env.do("POST", "/api/collections/email_users/confirm-verification", "", map[string]any{
		"token": token2,
	})
	if status != http.StatusNoContent {
		t.Fatalf("confirm-verification = %d %v, want 204", status, body)
	}
	status, rec := env.do("GET", "/api/collections/email_users/records/"+uid, su, nil)
	if status != http.StatusOK || rec["verified"] != true {
		t.Fatalf("verified record = %d %v", status, rec)
	}
	status, _ = env.do("POST", "/api/collections/email_users/confirm-verification", "", map[string]any{
		"token": token2,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("reused confirm-verification = %d, want 400", status)
	}
}

func TestPasswordResetAPI(t *testing.T) {
	env := newEmailAPIEnv(t, core.AuthPolicy{})
	_, _ = env.setupEmailUsers(t)
	status, login := env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "api-user@example.com",
		"password": "api-user-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, login)
	}
	oldToken, _ := login["token"].(string)

	status, _ = env.do("POST", "/api/collections/email_users/request-password-reset", "", map[string]any{
		"email": "missing@example.com",
	})
	if status != http.StatusNoContent || len(env.mail.Messages()) != 0 {
		t.Fatalf("unknown reset status=%d mails=%d", status, len(env.mail.Messages()))
	}
	status, _ = env.do("POST", "/api/collections/email_users/request-password-reset", "", map[string]any{
		"email": "api-user@example.com",
	})
	if status != http.StatusNoContent {
		t.Fatalf("request-password-reset = %d, want 204", status)
	}
	token := extractAPIMailToken(t, env.lastMail(t).TextBody, "Reset token:")

	status, body := env.do("POST", "/api/collections/email_users/confirm-password-reset", "", map[string]any{
		"token":           token,
		"password":        "api-user-pass-2",
		"passwordConfirm": "different-pass-2",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("mismatched confirm-password-reset = %d %v, want 400", status, body)
	}
	status, body = env.do("POST", "/api/collections/email_users/confirm-password-reset", "", map[string]any{
		"token":           token,
		"password":        "api-user-pass-2",
		"passwordConfirm": "api-user-pass-2",
	})
	if status != http.StatusNoContent {
		t.Fatalf("confirm-password-reset = %d %v, want 204", status, body)
	}
	status, _ = env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "api-user@example.com",
		"password": "api-user-pass-1",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("old password login = %d, want 400", status)
	}
	status, _ = env.do("POST", "/api/collections/email_users/auth-with-password", "", map[string]any{
		"identity": "api-user@example.com",
		"password": "api-user-pass-2",
	})
	if status != http.StatusOK {
		t.Fatalf("new password login = %d, want 200", status)
	}
	status, _ = env.do("POST", "/api/collections/email_users/auth-refresh", oldToken, nil)
	if status != http.StatusNotFound {
		t.Fatalf("old token refresh = %d, want 404", status)
	}

	status, _ = env.do("POST", "/api/collections/email_users/records", "", map[string]any{
		"email":           "fail-mail@example.com",
		"password":        "fail-mail-pass-1",
		"passwordConfirm": "fail-mail-pass-1",
	})
	if status != http.StatusOK {
		t.Fatalf("signup fail-mail = %d", status)
	}
	env.mail.FailNext(errors.New("smtp down"))
	before := len(env.mail.Messages())
	status, _ = env.do("POST", "/api/collections/email_users/request-password-reset", "", map[string]any{
		"email": "fail-mail@example.com",
	})
	if status != http.StatusNoContent || len(env.mail.Messages()) != before {
		t.Fatalf("mail failure response status=%d mails=%d", status, len(env.mail.Messages()))
	}
	status, _ = env.do("POST", "/api/collections/email_users/request-password-reset", "", map[string]any{
		"email": "fail-mail@example.com",
	})
	if status != http.StatusNoContent || len(env.mail.Messages()) != before+1 {
		t.Fatalf("retry after mail failure status=%d mails=%d", status, len(env.mail.Messages()))
	}
}
