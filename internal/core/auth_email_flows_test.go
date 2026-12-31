package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func TestVerificationEmailFlow(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()

	if err := env.app.RequestVerification(ctx, env.col, "nobody@example.com", "198.51.100.1"); err != nil {
		t.Fatalf("unknown email request: %v", err)
	}
	if len(env.mail.Messages()) != 0 {
		t.Fatalf("unknown email must not send mail: %v", env.mail.Messages())
	}

	rec := env.signup(t, "verify@example.com", "verify-pass-1")
	rid := strVal(rec, "id")
	if err := env.app.RequestVerification(ctx, env.col, "verify@example.com", "198.51.100.2"); err != nil {
		t.Fatalf("request verification: %v", err)
	}
	msg := env.latestMail(t)
	if len(msg.To) != 1 || msg.To[0] != "verify@example.com" {
		t.Fatalf("verification recipient = %v", msg.To)
	}
	if !strings.Contains(msg.Subject, "MailTest") || !strings.Contains(msg.TextBody, "email_users") ||
		!strings.Contains(msg.TextBody, "https://mailtest.example/verify-email?token=") {
		t.Fatalf("unexpected verification mail: %+v", msg)
	}
	token := extractMailToken(t, msg.TextBody, "Verification token:")
	stored, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeVerification)
	if err != nil {
		t.Fatalf("GetAuthToken: %v", err)
	}
	if strVal(stored, "tokenHash") != sha256Hex(token) || strings.Contains(fmt.Sprint(stored), token) {
		t.Fatalf("token storage must contain only its hash: %v", stored)
	}

	if err := env.app.RequestVerification(ctx, env.col, "verify@example.com", "198.51.100.2"); err != nil {
		t.Fatalf("cooldown request: %v", err)
	}
	if len(env.mail.Messages()) != 1 {
		t.Fatalf("cooldown should suppress duplicate mail, got %d", len(env.mail.Messages()))
	}

	env.advance(time.Minute + time.Second)
	if err := env.app.RequestVerification(ctx, env.col, "verify@example.com", "198.51.100.2"); err != nil {
		t.Fatalf("resend request: %v", err)
	}
	if len(env.mail.Messages()) != 2 {
		t.Fatalf("resend messages = %d, want 2", len(env.mail.Messages()))
	}
	token2 := extractMailToken(t, env.latestMail(t).TextBody, "Verification token:")
	if err := env.app.ConfirmVerification(ctx, env.col, token, "198.51.100.30"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("superseded token err = %v, want ErrInvalidToken", err)
	}
	if err := env.app.ConfirmVerification(ctx, env.col, token2, "198.51.100.30"); err != nil {
		t.Fatalf("ConfirmVerification: %v", err)
	}
	storedRec, err := env.st.GetRecord(ctx, collectionID(env.col), rid)
	if err != nil || !boolVal(storedRec, "verified") {
		t.Fatalf("record after verification = %v err=%v", storedRec, err)
	}
	if err := env.app.ConfirmVerification(ctx, env.col, token2, "198.51.100.30"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("reused token err = %v, want ErrInvalidToken", err)
	}

	other := env.signup(t, "expired-verify@example.com", "verify-pass-2")
	if err := env.app.RequestVerification(ctx, env.col, "expired-verify@example.com", "198.51.100.3"); err != nil {
		t.Fatalf("request expired verification: %v", err)
	}
	expiredToken := extractMailToken(t, env.latestMail(t).TextBody, "Verification token:")
	env.advance(time.Hour + time.Second)
	if err := env.app.ConfirmVerification(ctx, env.col, expiredToken, "198.51.100.31"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired token err = %v, want ErrInvalidToken", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), strVal(other, "id"), authTokenTypeVerification); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired token should be removed, err=%v", err)
	}
}

func TestPasswordResetEmailFlow(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()
	rec := env.signup(t, "reset@example.com", "old-password-1")
	rid := strVal(rec, "id")
	oldToken := env.login(t, "reset@example.com", "old-password-1")

	if err := env.app.RequestPasswordReset(ctx, env.col, "missing@example.com", "198.51.100.10"); err != nil {
		t.Fatalf("unknown reset request: %v", err)
	}
	if len(env.mail.Messages()) != 0 {
		t.Fatal("unknown reset email must not send mail")
	}
	if err := env.app.RequestPasswordReset(ctx, env.col, "reset@example.com", "198.51.100.10"); err != nil {
		t.Fatalf("request reset: %v", err)
	}
	token := extractMailToken(t, env.latestMail(t).TextBody, "Reset token:")
	if !strings.Contains(env.latestMail(t).TextBody, "https://mailtest.example/reset-password?token=") {
		t.Fatalf("unexpected reset body: %s", env.latestMail(t).TextBody)
	}

	err := env.app.ConfirmPasswordReset(ctx, env.col, token, "new-password-1", "different-password", "198.51.100.32")
	assertValidationError(t, err, "passwordConfirm")
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypePasswordReset); err != nil {
		t.Fatalf("mismatched confirmation must not consume token: %v", err)
	}
	if err := env.app.ConfirmPasswordReset(ctx, env.col, token, "new-password-1", "new-password-1", "198.51.100.32"); err != nil {
		t.Fatalf("ConfirmPasswordReset: %v", err)
	}
	if _, err := env.app.Authenticate(ctx, oldToken); !errors.Is(err, ErrAuth) {
		t.Fatalf("old auth token err = %v, want ErrAuth", err)
	}
	if _, _, err := env.app.AuthWithPassword(ctx, env.col, "reset@example.com", "old-password-1"); !errors.Is(err, ErrAuth) {
		t.Fatalf("old password login err = %v, want ErrAuth", err)
	}
	if _, _, err := env.app.AuthWithPassword(ctx, env.col, "reset@example.com", "new-password-1"); err != nil {
		t.Fatalf("new password login: %v", err)
	}
	if err := env.app.ConfirmPasswordReset(ctx, env.col, token, "another-pass-1", "another-pass-1", "198.51.100.32"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("reused reset token err = %v, want ErrInvalidToken", err)
	}

	failed := env.signup(t, "mail-fail@example.com", "fail-pass-1")
	env.mail.FailNext(errors.New("smtp down"))
	err = env.app.RequestPasswordReset(ctx, env.col, "mail-fail@example.com", "198.51.100.11")
	if !errors.Is(err, ErrMailDelivery) {
		t.Fatalf("mail failure err = %v, want ErrMailDelivery", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), strVal(failed, "id"), authTokenTypePasswordReset); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("failed delivery left token: %v", err)
	}
	before := len(env.mail.Messages())
	if err := env.app.RequestPasswordReset(ctx, env.col, "mail-fail@example.com", "198.51.100.11"); err != nil {
		t.Fatalf("retry after mail failure: %v", err)
	}
	if len(env.mail.Messages()) != before+1 {
		t.Fatal("retry after mail failure should send mail immediately")
	}

	env.signup(t, "expired-reset@example.com", "expired-pass-1")
	if err := env.app.RequestPasswordReset(ctx, env.col, "expired-reset@example.com", "198.51.100.12"); err != nil {
		t.Fatalf("request expired reset: %v", err)
	}
	expiredToken := extractMailToken(t, env.latestMail(t).TextBody, "Reset token:")
	env.advance(time.Hour + time.Second)
	if err := env.app.ConfirmPasswordReset(ctx, env.col, expiredToken, "new-pass-1", "new-pass-1", "198.51.100.33"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired reset err = %v, want ErrInvalidToken", err)
	}
}
