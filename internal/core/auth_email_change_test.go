package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

func TestEmailChangeFlowAndSessionRevocation(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()
	rec := env.signup(t, "change@example.com", "change-pass-1")
	rid := strVal(rec, "id")
	env.signup(t, "taken@example.com", "taken-pass-1")
	token := env.login(t, "change@example.com", "change-pass-1")
	actor, err := env.app.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	client := env.app.Realtime().Register("127.0.0.1")
	if err := env.app.Realtime().Subscribe(client.ID(), "127.0.0.1", actor, []string{"email_users/*"}); err != nil {
		t.Fatalf("Realtime Subscribe: %v", err)
	}

	if err := env.app.RequestVerification(ctx, env.col, "change@example.com", "198.51.100.20"); err != nil {
		t.Fatalf("request verification before change: %v", err)
	}
	verificationToken := extractMailToken(t, env.latestMail(t).TextBody, "Verification token:")

	err = env.app.RequestEmailChange(ctx, env.col, nil, "new@example.com", "198.51.100.20")
	var forbidden *ForbiddenError
	if !errors.As(err, &forbidden) {
		t.Fatalf("anonymous email change err = %v, want ForbiddenError", err)
	}
	err = env.app.RequestEmailChange(ctx, env.col, actor, "taken@example.com", "198.51.100.20")
	assertValidationError(t, err, "newEmail")
	err = env.app.RequestEmailChange(ctx, env.col, actor, "change@example.com", "198.51.100.20")
	assertValidationError(t, err, "newEmail")

	if err := env.app.RequestEmailChange(ctx, env.col, actor, "new@example.com", "198.51.100.20"); err != nil {
		t.Fatalf("RequestEmailChange: %v", err)
	}
	msg := env.latestMail(t)
	if len(msg.To) != 1 || msg.To[0] != "new@example.com" || !strings.Contains(msg.TextBody, "new@example.com") {
		t.Fatalf("unexpected email change mail: %+v", msg)
	}
	changeToken := extractMailToken(t, msg.TextBody, "Confirmation token:")

	err = env.app.ConfirmEmailChange(ctx, env.col, changeToken, "wrong-password", "198.51.100.20")
	assertValidationError(t, err, "password")
	if err := env.app.ConfirmEmailChange(ctx, env.col, changeToken, "change-pass-1", "198.51.100.20"); err != nil {
		t.Fatalf("ConfirmEmailChange: %v", err)
	}
	updated, err := env.st.GetRecord(ctx, collectionID(env.col), rid)
	if err != nil {
		t.Fatalf("GetRecord after email change: %v", err)
	}
	if strVal(updated, "email") != "new@example.com" || !boolVal(updated, "verified") {
		t.Fatalf("updated record = %v", updated)
	}
	if strVal(updated, "tokenKey") == strVal(rec, "tokenKey") {
		t.Fatal("email change must rotate tokenKey")
	}
	if _, err := env.app.Authenticate(ctx, token); !errors.Is(err, ErrAuth) {
		t.Fatalf("old auth token err = %v, want ErrAuth", err)
	}
	if err := env.app.Realtime().Subscribe(client.ID(), "127.0.0.1", nil, []string{"email_users/*"}); err != nil {
		t.Fatalf("realtime actor should be cleared after email change: %v", err)
	}
	if _, _, err := env.app.AuthWithPassword(ctx, env.col, "change@example.com", "change-pass-1"); !errors.Is(err, ErrAuth) {
		t.Fatalf("old email login err = %v, want ErrAuth", err)
	}
	if _, _, err := env.app.AuthWithPassword(ctx, env.col, "new@example.com", "change-pass-1"); err != nil {
		t.Fatalf("new email login: %v", err)
	}
	if err := env.app.ConfirmEmailChange(ctx, env.col, changeToken, "change-pass-1", "198.51.100.20"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("reused email change token err = %v, want ErrInvalidToken", err)
	}
	if err := env.app.ConfirmVerification(ctx, env.col, verificationToken, "198.51.100.21"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("old verification token err = %v, want ErrInvalidToken", err)
	}
}

func TestAuthRequestRateLimitAndMailerMissing(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{MaxRequestsPerMinute: 2})
	ctx := context.Background()
	if err := env.app.RequestVerification(ctx, env.col, "a@example.com", "203.0.113.1"); err != nil {
		t.Fatalf("request 1: %v", err)
	}
	if err := env.app.RequestVerification(ctx, env.col, "b@example.com", "203.0.113.1"); err != nil {
		t.Fatalf("request 2: %v", err)
	}
	err := env.app.RequestVerification(ctx, env.col, "c@example.com", "203.0.113.1")
	var rate *RateLimitError
	if !errors.As(err, &rate) || rate.RetryAfter <= 0 {
		t.Fatalf("request 3 err = %v, want RateLimitError", err)
	}

	env2 := newEmailTestEnv(t, AuthPolicy{})
	env2.app.SetMailer(nil)
	if err := env2.app.RequestVerification(ctx, env2.col, "a@example.com", "203.0.113.2"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("missing mailer err = %v, want ErrMailNotConfigured", err)
	}
	var forbidden *ForbiddenError
	if err := env2.app.RequestEmailChange(ctx, env2.col, nil, "new@example.com", "203.0.113.2"); !errors.As(err, &forbidden) {
		t.Fatalf("missing actor email change err = %v, want ForbiddenError", err)
	}
	env2.signup(t, "no-mailer@example.com", "no-mailer-pass-1")
	token := env2.login(t, "no-mailer@example.com", "no-mailer-pass-1")
	actor, err := env2.app.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if err := env2.app.RequestEmailChange(ctx, env2.col, actor, "new@example.com", "203.0.113.2"); !errors.Is(err, ErrMailNotConfigured) {
		t.Fatalf("missing mailer email change err = %v, want ErrMailNotConfigured", err)
	}

	env3 := newEmailTestEnv(t, AuthPolicy{})
	custom, err := mailer.LoadTemplates(t.TempDir())
	if err != nil {
		t.Fatalf("LoadTemplates empty dir: %v", err)
	}
	env3.app.SetMailTemplates(custom)
	if err := env3.app.RequestVerification(ctx, env3.col, "custom@example.com", "203.0.113.3"); err != nil {
		t.Fatalf("request verification with template dir: %v", err)
	}
}
