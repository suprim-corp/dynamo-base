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

var testTOTPKey = []byte("0123456789abcdef0123456789abcdef")

func totpTestCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	raw, err := decodeTOTPSecret(secret)
	if err != nil {
		t.Fatalf("decode secret: %v", err)
	}
	return totpCode(raw, uint64(at.Unix()/totpPeriod))
}

func setupTOTPActor(t *testing.T, env *emailTestEnv, email string) (string, *Actor) {
	t.Helper()
	ctx := context.Background()
	env.signup(t, email, "totp-pass-1")
	token := env.login(t, email, "totp-pass-1")
	actor, err := env.app.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	return token, actor
}

func TestTOTPEnrollConfirmDisableAndReenroll(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetTOTPKey(testTOTPKey)
	ctx := context.Background()
	_, actor := setupTOTPActor(t, env, "enroll@example.com")
	ip := "198.51.100.50"

	if _, _, err := env.app.EnrollTOTP(ctx, env.col, actor, "wrong-password", ip); err == nil {
		t.Fatal("enroll with wrong password must fail")
	}
	secret, uri, err := env.app.EnrollTOTP(ctx, env.col, actor, "totp-pass-1", ip)
	if err != nil || secret == "" || !strings.Contains(uri, secret) {
		t.Fatalf("EnrollTOTP secret=%q uri=%q err=%v", secret, uri, err)
	}
	rid := strVal(actor.Record, "id")
	pending, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTPPending)
	if err != nil || strings.Contains(fmt.Sprint(pending), secret) {
		t.Fatalf("pending TOTP item leaked secret: %v err=%v", pending, err)
	}
	if !strings.HasPrefix(strVal(pending, "encryptedSecret"), "v1.") {
		t.Fatalf("pending secret not encrypted: %v", pending)
	}

	code := totpTestCode(t, secret, env.now)
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, "000000", ip); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("confirm wrong code err = %v", err)
	}
	oldToken := env.login(t, "enroll@example.com", "totp-pass-1")
	actor, _ = env.app.Authenticate(ctx, oldToken)
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, code, ip); err != nil {
		t.Fatalf("ConfirmTOTP: %v", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTPPending); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("pending item after confirm err=%v", err)
	}
	active, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP)
	if err != nil || strings.Contains(fmt.Sprint(active), secret) || !strings.HasPrefix(strVal(active, "encryptedSecret"), "v1.") {
		t.Fatalf("active TOTP item = %v err=%v", active, err)
	}
	if _, err := env.app.Authenticate(ctx, oldToken); !errors.Is(err, ErrAuth) {
		t.Fatalf("old token after TOTP confirm err = %v, want ErrAuth", err)
	}
	if _, _, err := env.app.EnrollTOTP(ctx, env.col, actor, "totp-pass-1", ip); err == nil {
		t.Fatal("enroll while active must fail")
	}

	tokenAfterConfirm := env.login(t, "enroll@example.com", "totp-pass-1")
	actor, _ = env.app.Authenticate(ctx, tokenAfterConfirm)
	if err := env.app.DisableTOTP(ctx, env.col, actor, "wrong", ip); err == nil {
		t.Fatal("disable with wrong password must fail")
	}
	if err := env.app.DisableTOTP(ctx, env.col, actor, "totp-pass-1", ip); err != nil {
		t.Fatalf("DisableTOTP: %v", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("active TOTP after disable err=%v", err)
	}
	if _, err := env.app.Authenticate(ctx, tokenAfterConfirm); !errors.Is(err, ErrAuth) {
		t.Fatalf("token after disable err = %v, want ErrAuth", err)
	}

	tokenAfterDisable := env.login(t, "enroll@example.com", "totp-pass-1")
	actor, _ = env.app.Authenticate(ctx, tokenAfterDisable)
	secret2, _, err := env.app.EnrollTOTP(ctx, env.col, actor, "totp-pass-1", ip)
	if err != nil || secret2 == secret {
		t.Fatalf("re-enroll secret=%q err=%v", secret2, err)
	}
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, totpTestCode(t, secret2, env.now), ip); err != nil {
		t.Fatalf("re-enroll confirm: %v", err)
	}
}

func TestTOTPConfirmAttemptLimitAndExpiry(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{MaxChallengeAttempts: 2})
	env.app.SetTOTPKey(testTOTPKey)
	_, actor := setupTOTPActor(t, env, "attempts@example.com")
	ctx := context.Background()
	secret, _, err := env.app.EnrollTOTP(ctx, env.col, actor, "totp-pass-1", "198.51.100.51")
	if err != nil {
		t.Fatalf("EnrollTOTP: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := env.app.ConfirmTOTP(ctx, env.col, actor, "000000", "198.51.100.51"); !errors.Is(err, ErrInvalidTOTP) {
			t.Fatalf("wrong confirm %d err=%v", i, err)
		}
	}
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, totpTestCode(t, secret, env.now), "198.51.100.51"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("exhausted pending confirm err = %v", err)
	}

	env2 := newEmailTestEnv(t, AuthPolicy{})
	env2.app.SetTOTPKey(testTOTPKey)
	_, actor2 := setupTOTPActor(t, env2, "expired@example.com")
	secret2, _, err := env2.app.EnrollTOTP(context.Background(), env2.col, actor2, "totp-pass-1", "198.51.100.52")
	if err != nil {
		t.Fatalf("enroll expired: %v", err)
	}
	env2.advance(11 * time.Minute)
	if err := env2.app.ConfirmTOTP(context.Background(), env2.col, actor2, totpTestCode(t, secret2, env2.now), "198.51.100.52"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("expired pending confirm err = %v", err)
	}
}

func TestTOTPMFARequiresDifferentStepAndRejectsReplay(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetTOTPKey(testTOTPKey)
	enableOTPAndMFA(t, env, true, false, "")
	ctx := context.Background()
	_, actor := setupTOTPActor(t, env, "totpmfa@example.com")
	secret, _, err := env.app.EnrollTOTP(ctx, env.col, actor, "totp-pass-1", "198.51.100.60")
	if err != nil {
		t.Fatalf("EnrollTOTP: %v", err)
	}
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, totpTestCode(t, secret, env.now), "198.51.100.60"); err != nil {
		t.Fatalf("ConfirmTOTP: %v", err)
	}
	env.advance(30 * time.Second)
	col, err := env.app.UpdateCollection(ctx, collectionID(env.col), map[string]any{
		"mfa": map[string]any{"enabled": true, "duration": 600, "rule": ""},
	})
	if err != nil {
		t.Fatalf("enable MFA: %v", err)
	}
	env.col = col

	_, _, err = env.app.AuthWithPassword(ctx, env.col, "totpmfa@example.com", "totp-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("password MFA err = %v", err)
	}
	code := totpTestCode(t, secret, env.now)
	if _, _, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, "000000", "198.51.100.60"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("wrong TOTP err = %v", err)
	}
	token, rec, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, code, "198.51.100.60")
	if err != nil || token == "" || rec["email"] != "totpmfa@example.com" {
		t.Fatalf("AuthWithTOTP token=%q rec=%v err=%v", token, rec, err)
	}
	if _, err := env.app.Authenticate(ctx, token); err != nil {
		t.Fatalf("authenticate TOTP token: %v", err)
	}

	_, _, err = env.app.AuthWithPassword(ctx, env.col, "totpmfa@example.com", "totp-pass-1")
	if !errors.As(err, &mfaErr) {
		t.Fatalf("second password MFA err = %v", err)
	}
	if _, _, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, code, "198.51.100.60"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("replayed TOTP code err = %v, want ErrInvalidTOTP", err)
	}
	env.advance(31 * time.Second)
	_, _, err = env.app.AuthWithPassword(ctx, env.col, "totpmfa@example.com", "totp-pass-1")
	if !errors.As(err, &mfaErr) {
		t.Fatalf("third password MFA err = %v", err)
	}
	if _, _, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, totpTestCode(t, secret, env.now), "198.51.100.60"); err != nil {
		t.Fatalf("fresh TOTP code err = %v", err)
	}
}

func TestTOTPNotConfiguredAndUnenrolledUser(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	_, actor := setupTOTPActor(t, env, "nokey@example.com")
	if _, _, err := env.app.EnrollTOTP(context.Background(), env.col, actor, "totp-pass-1", "198.51.100.70"); !errors.Is(err, ErrTOTPNotConfigured) {
		t.Fatalf("missing key enroll err = %v", err)
	}
	env.app.SetTOTPKey(testTOTPKey)
	enableOTPAndMFA(t, env, true, true, "")
	_, _, err := env.app.AuthWithPassword(context.Background(), env.col, "nokey@example.com", "totp-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("MFA challenge err = %v", err)
	}
	if _, _, err := env.app.AuthWithTOTP(context.Background(), env.col, mfaErr.MfaID, "123456", "198.51.100.70"); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("unenrolled TOTP err = %v", err)
	}
}
