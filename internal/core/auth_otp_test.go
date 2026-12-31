package core

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func enableOTPAndMFA(t *testing.T, env *emailTestEnv, otpEnabled, mfaEnabled bool, mfaRule string) {
	t.Helper()
	ctx := context.Background()
	patch := map[string]any{
		"otp": map[string]any{"enabled": otpEnabled, "duration": 180, "length": 8},
	}
	if mfaEnabled {
		patch["mfa"] = map[string]any{"enabled": true, "duration": 600, "rule": mfaRule}
	}
	col, err := env.app.UpdateCollection(ctx, collectionID(env.col), patch)
	if err != nil {
		t.Fatalf("enable OTP/MFA: %v", err)
	}
	env.col = col
}

func TestOTPRequestVerifyReplayCooldownExpiryAndMailFailure(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "12345678" })
	enableOTPAndMFA(t, env, true, false, "")
	ctx := context.Background()
	env.signup(t, "otp@example.com", "otp-pass-1")

	unknownID, err := env.app.RequestOTP(ctx, env.col, "missing@example.com", "198.51.100.1")
	if err != nil || unknownID == "" {
		t.Fatalf("unknown email request otpId=%q err=%v", unknownID, err)
	}
	if len(env.mail.Messages()) != 0 {
		t.Fatal("unknown email must not send OTP mail")
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, unknownID, "12345678", "", "198.51.100.1"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("unknown otpId auth err = %v, want ErrInvalidOTP", err)
	}

	otpID, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.2")
	if err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	msg := env.latestMail(t)
	if len(msg.To) != 1 || msg.To[0] != "otp@example.com" || !strings.Contains(msg.Subject, "MailTest") {
		t.Fatalf("unexpected OTP mail: %+v", msg)
	}
	if code := extractMailToken(t, msg.TextBody, "One-time password:"); code != "12345678" {
		t.Fatalf("OTP code = %q", code)
	}
	if !strings.Contains(msg.TextBody, "OTP ID: "+otpID) {
		t.Fatalf("OTP mail missing otpId: %s", msg.TextBody)
	}

	again, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.2")
	if err != nil || again != otpID || len(env.mail.Messages()) != 1 {
		t.Fatalf("cooldown reuse otpId=%q want %q err=%v mails=%d", again, otpID, err, len(env.mail.Messages()))
	}
	env.advance(61 * time.Second)
	newID, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.3")
	if err != nil || newID == otpID || len(env.mail.Messages()) != 2 {
		t.Fatalf("resend otpId=%q old=%q err=%v mails=%d", newID, otpID, err, len(env.mail.Messages()))
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "12345678", "", "198.51.100.3"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("superseded OTP err = %v, want ErrInvalidOTP", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, newID, "00000000", "", "198.51.100.3"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("wrong OTP err = %v, want ErrInvalidOTP", err)
	}
	token, rec, err := env.app.AuthWithOTP(ctx, env.col, newID, "12345678", "", "198.51.100.3")
	if err != nil || token == "" || rec["verified"] != true {
		t.Fatalf("AuthWithOTP token=%q rec=%v err=%v", token, rec, err)
	}
	if _, err := env.app.Authenticate(ctx, token); err != nil {
		t.Fatalf("authenticate issued OTP token: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, newID, "12345678", "", "198.51.100.3"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("replayed OTP err = %v, want ErrInvalidOTP", err)
	}

	env.advance(61 * time.Second)
	expiredID, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.4")
	if err != nil {
		t.Fatalf("request expired OTP: %v", err)
	}
	env.advance(181 * time.Second)
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, expiredID, "12345678", "", "198.51.100.4"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("expired OTP err = %v, want ErrInvalidOTP", err)
	}

	env.mail.FailNext(errors.New("smtp down"))
	dummyID, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.5")
	if !errors.Is(err, ErrMailDelivery) || dummyID == "" {
		t.Fatalf("mail failure otpId=%q err=%v", dummyID, err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), strVal(rec, "id"), authTokenTypeOTP); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("mail failure left OTP token: %v", err)
	}
	before := len(env.mail.Messages())
	if _, err := env.app.RequestOTP(ctx, env.col, "otp@example.com", "198.51.100.6"); err != nil {
		t.Fatalf("retry after mail failure: %v", err)
	}
	if len(env.mail.Messages()) != before+1 {
		t.Fatal("retry after mail failure should send mail")
	}
}

func TestOTPAttemptLimitAndRequestRateLimit(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{MaxChallengeAttempts: 2})
	env.app.SetOTPGenerator(func(int) string { return "22223333" })
	enableOTPAndMFA(t, env, true, false, "")
	ctx := context.Background()
	rec := env.signup(t, "limit@example.com", "limit-pass-1")

	otpID, err := env.app.RequestOTP(ctx, env.col, "limit@example.com", "198.51.100.21")
	if err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "00000000", "", "198.51.100.21"); !errors.Is(err, ErrInvalidOTP) {
			t.Fatalf("wrong attempt %d err = %v", i, err)
		}
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), strVal(rec, "id"), authTokenTypeOTP); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("exhausted OTP still stored: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "22223333", "", "198.51.100.21"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("exhausted OTP auth err = %v", err)
	}

	rateEnv := newEmailTestEnv(t, AuthPolicy{MaxRequestsPerMinute: 2})
	enableOTPAndMFA(t, rateEnv, true, false, "")
	for i := 0; i < 2; i++ {
		if _, err := rateEnv.app.RequestOTP(ctx, rateEnv.col, "missing-"+string(rune('a'+i))+"@example.com", "198.51.100.20"); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	var rl *RateLimitError
	if _, err := rateEnv.app.RequestOTP(ctx, rateEnv.col, "missing-c@example.com", "198.51.100.20"); !errors.As(err, &rl) {
		t.Fatalf("rate limit err = %v, want *RateLimitError", err)
	}
}

func TestMFAPasswordThenOTPAndReplayProtection(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "87654321" })
	enableOTPAndMFA(t, env, true, true, "")
	ctx := context.Background()
	rec := env.signup(t, "mfa@example.com", "mfa-pass-1")
	rid := strVal(rec, "id")

	_, _, err := env.app.AuthWithPassword(ctx, env.col, "mfa@example.com", "mfa-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) || mfaErr.MfaID == "" {
		t.Fatalf("first password auth err = %v, want MFARequiredError", err)
	}
	mfaID := mfaErr.MfaID
	if _, _, err := env.app.AuthWithPasswordWithMFA(ctx, env.col, "mfa@example.com", "mfa-pass-1", mfaID); !errors.Is(err, ErrMFADifferentMethod) {
		t.Fatalf("same-method second factor err = %v, want ErrMFADifferentMethod", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeMFA); err != nil {
		t.Fatalf("same-method rejection must keep challenge: %v", err)
	}

	env.mail.Reset()
	otpID, err := env.app.RequestOTP(ctx, env.col, "mfa@example.com", "198.51.100.30")
	if err != nil {
		t.Fatalf("RequestOTP for MFA: %v", err)
	}
	token, rec2, err := env.app.AuthWithOTP(ctx, env.col, otpID, "87654321", mfaID, "198.51.100.30")
	if err != nil || token == "" || rec2["email"] != "mfa@example.com" {
		t.Fatalf("password+OTP MFA token=%q rec=%v err=%v", token, rec2, err)
	}
	if _, err := env.app.Authenticate(ctx, token); err != nil {
		t.Fatalf("authenticate MFA token: %v", err)
	}
	env.advance(61 * time.Second)
	otpID2, err := env.app.RequestOTP(ctx, env.col, "mfa@example.com", "198.51.100.31")
	if err != nil {
		t.Fatalf("second OTP request: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID2, "87654321", mfaID, "198.51.100.31"); !errors.Is(err, ErrInvalidMFA) {
		t.Fatalf("replayed mfaId err = %v, want ErrInvalidMFA", err)
	}

	_, _, err = env.app.AuthWithPassword(ctx, env.col, "mfa@example.com", "mfa-pass-1")
	if !errors.As(err, &mfaErr) {
		t.Fatalf("fresh MFA challenge err = %v", err)
	}
	env.advance(601 * time.Second)
	otpID3, err := env.app.RequestOTP(ctx, env.col, "mfa@example.com", "198.51.100.32")
	if err != nil {
		t.Fatalf("third OTP request: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID3, "87654321", mfaErr.MfaID, "198.51.100.32"); !errors.Is(err, ErrInvalidMFA) {
		t.Fatalf("expired MFA challenge err = %v, want ErrInvalidMFA", err)
	}
}

func TestMFAOTPFirstThenPasswordSecond(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "11223344" })
	enableOTPAndMFA(t, env, true, true, "")
	ctx := context.Background()
	env.signup(t, "otpfirst@example.com", "otpfirst-pass-1")
	otpID, err := env.app.RequestOTP(ctx, env.col, "otpfirst@example.com", "198.51.100.40")
	if err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	_, _, err = env.app.AuthWithOTP(ctx, env.col, otpID, "11223344", "", "198.51.100.40")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("OTP first factor err = %v, want MFARequiredError", err)
	}
	token, _, err := env.app.AuthWithPasswordWithMFA(ctx, env.col, "otpfirst@example.com", "otpfirst-pass-1", mfaErr.MfaID)
	if err != nil || token == "" {
		t.Fatalf("password second factor token=%q err=%v", token, err)
	}
}
