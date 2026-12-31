package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

type failMFAConsumeStore struct {
	store.Store
	fail bool
}

func (s *failMFAConsumeStore) ConsumeAuthToken(ctx context.Context, cid, rid, typ, hash string) (map[string]any, error) {
	if s.fail && typ == authTokenTypeMFA {
		s.fail = false
		return nil, errors.New("injected MFA consume failure")
	}
	return s.Store.ConsumeAuthToken(ctx, cid, rid, typ, hash)
}

func TestMFAPasswordChallengeAttemptLimit(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{MaxChallengeAttempts: 2})
	enableOTPAndMFA(t, env, true, true, "")
	ctx := context.Background()
	rec := env.signup(t, "mpass@example.com", "mpass-pass-1")
	_, _, err := env.app.AuthWithPassword(ctx, env.col, "mpass@example.com", "mpass-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("password challenge err = %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := env.app.AuthWithPasswordWithMFA(ctx, env.col, "mpass@example.com", "wrong-pass", mfaErr.MfaID); !errors.Is(err, ErrAuth) {
			t.Fatalf("wrong password attempt %d err = %v", i, err)
		}
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), strVal(rec, "id"), authTokenTypeMFA); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("MFA challenge after wrong password limit err=%v", err)
	}
	if _, _, err := env.app.AuthWithPasswordWithMFA(ctx, env.col, "mpass@example.com", "mpass-pass-1", mfaErr.MfaID); !errors.Is(err, ErrInvalidMFA) {
		t.Fatalf("correct password with exhausted challenge err = %v", err)
	}
}

func TestMFAOTPChallengeAttemptLimitAndCredentialPreservation(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{MaxChallengeAttempts: 2})
	env.app.SetOTPGenerator(func(int) string { return "55667788" })
	enableOTPAndMFA(t, env, true, true, "")
	ctx := context.Background()
	rec := env.signup(t, "motp@example.com", "motp-pass-1")
	rid := strVal(rec, "id")
	_, _, err := env.app.AuthWithPassword(ctx, env.col, "motp@example.com", "motp-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("password challenge err = %v", err)
	}

	otpID, err := env.app.RequestOTP(ctx, env.col, "motp@example.com", "198.51.100.80")
	if err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "00000000", mfaErr.MfaID, "198.51.100.80"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("first wrong OTP err = %v", err)
	}
	env.advance(61 * time.Second)
	otpID2, err := env.app.RequestOTP(ctx, env.col, "motp@example.com", "198.51.100.81")
	if err != nil {
		t.Fatalf("second RequestOTP: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID2, "00000000", mfaErr.MfaID, "198.51.100.81"); !errors.Is(err, ErrInvalidOTP) {
		t.Fatalf("second wrong OTP err = %v", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeMFA); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("MFA challenge after wrong OTP limit err=%v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID2, "55667788", mfaErr.MfaID, "198.51.100.81"); !errors.Is(err, ErrInvalidMFA) {
		t.Fatalf("exhausted challenge with correct OTP err = %v", err)
	}
	if _, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeOTP); err != nil {
		t.Fatalf("correct OTP was burned by invalid challenge: %v", err)
	}
}

func TestMFAChallengeFailureDoesNotBurnOTP(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "99887766" })
	enableOTPAndMFA(t, env, true, true, "")
	ctx := context.Background()
	rec := env.signup(t, "burnotp@example.com", "burnotp-pass-1")
	_, _, err := env.app.AuthWithPassword(ctx, env.col, "burnotp@example.com", "burnotp-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("password challenge err = %v", err)
	}
	otpID, err := env.app.RequestOTP(ctx, env.col, "burnotp@example.com", "198.51.100.82")
	if err != nil {
		t.Fatalf("RequestOTP: %v", err)
	}
	bogusMFA, err := newAuthTokenValue(strVal(rec, "id"))
	if err != nil {
		t.Fatalf("bogus mfa id: %v", err)
	}
	if _, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "99887766", bogusMFA, "198.51.100.82"); !errors.Is(err, ErrInvalidMFA) {
		t.Fatalf("invalid MFA with valid OTP err = %v", err)
	}
	token, _, err := env.app.AuthWithOTP(ctx, env.col, otpID, "99887766", mfaErr.MfaID, "198.51.100.82")
	if err != nil || token == "" {
		t.Fatalf("valid OTP after failed challenge token=%q err=%v", token, err)
	}
}

func TestTOTPVerifyRejectsChangedSecretAndFailedChallengeDoesNotBurnCode(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetTOTPKey(testTOTPKey)
	enableOTPAndMFA(t, env, true, false, "")
	ctx := context.Background()
	rec := env.signup(t, "totpsec@example.com", "totpsec-pass-1")
	rid := strVal(rec, "id")
	secret, _, err := env.app.EnrollTOTP(ctx, env.col, actorForRecord(t, env, rid), "totpsec-pass-1", "198.51.100.83")
	if err != nil {
		t.Fatalf("EnrollTOTP: %v", err)
	}
	token := env.login(t, "totpsec@example.com", "totpsec-pass-1")
	actor, err := env.app.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if err := env.app.ConfirmTOTP(ctx, env.col, actor, totpTestCode(t, secret, env.now), "198.51.100.83"); err != nil {
		t.Fatalf("ConfirmTOTP: %v", err)
	}
	col, err := env.app.UpdateCollection(ctx, collectionID(env.col), map[string]any{
		"mfa": map[string]any{"enabled": true, "duration": 600, "rule": ""},
	})
	if err != nil {
		t.Fatalf("enable MFA: %v", err)
	}
	env.col = col
	env.advance(30 * time.Second)
	_, _, err = env.app.AuthWithPassword(ctx, env.col, "totpsec@example.com", "totpsec-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) {
		t.Fatalf("password challenge err = %v", err)
	}
	code := totpTestCode(t, secret, env.now)
	activeBefore, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP)
	if err != nil {
		t.Fatalf("active before: %v", err)
	}
	env.app.st = &failMFAConsumeStore{Store: env.app.st, fail: true}
	if _, _, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, code, "198.51.100.83"); err == nil {
		t.Fatal("expected injected MFA consume failure")
	}
	activeAfter, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP)
	if err != nil {
		t.Fatalf("active after: %v", err)
	}
	if intVal(activeAfter, "lastUsedStep", -1) != intVal(activeBefore, "lastUsedStep", -2) {
		t.Fatal("failed MFA challenge stamped the TOTP step")
	}
	env.app.st = env.st
	if _, _, err := env.app.AuthWithTOTP(ctx, env.col, mfaErr.MfaID, code, "198.51.100.83"); err != nil {
		t.Fatalf("retry after failed challenge: %v", err)
	}

	active, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP)
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	verifiedSecret := strVal(active, "encryptedSecret")
	newSecret, err := generateTOTPSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	newEncrypted, err := encryptTOTPSecret(env.app.totpKey, []byte(newSecret), totpAAD(collectionID(env.col), rid))
	if err != nil {
		t.Fatalf("encrypt secret: %v", err)
	}
	replaced := cloneMap(active)
	replaced["encryptedSecret"] = newEncrypted
	replaced["lastUsedStep"] = int64(0)
	replaced["etag"] = newEtag()
	if err := env.st.PutAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP, replaced); err != nil {
		t.Fatalf("replace active: %v", err)
	}
	if err := env.app.commitTOTPStep(ctx, collectionID(env.col), rid, verifiedSecret, 999999); !errors.Is(err, ErrInvalidTOTP) {
		t.Fatalf("commit old secret err = %v, want ErrInvalidTOTP", err)
	}
	after, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeTOTP)
	if err != nil || intVal(after, "lastUsedStep", -1) != 0 || strVal(after, "encryptedSecret") != newEncrypted {
		t.Fatalf("changed secret was stamped: %v err=%v", after, err)
	}
}

func actorForRecord(t *testing.T, env *emailTestEnv, rid string) *Actor {
	t.Helper()
	ctx := context.Background()
	token := env.login(t, "totpsec@example.com", "totpsec-pass-1")
	actor, err := env.app.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if strVal(actor.Record, "id") != rid {
		t.Fatalf("actor record id = %v, want %s", actor.Record["id"], rid)
	}
	return actor
}

func TestOTPRequiresPepperAndUsesKeyedHash(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	env.app.SetOTPGenerator(func(int) string { return "13572468" })
	enableOTPAndMFA(t, env, true, false, "")
	ctx := context.Background()
	rec := env.signup(t, "pepper@example.com", "pepper-pass-1")
	rid := strVal(rec, "id")
	env.app.SetOTPPepper(nil)
	if _, err := env.app.RequestOTP(ctx, env.col, "pepper@example.com", "198.51.100.84"); !errors.Is(err, ErrOTPNotConfigured) {
		t.Fatalf("missing pepper err = %v, want ErrOTPNotConfigured", err)
	}
	env.app.SetOTPPepper([]byte("0123456789abcdef0123456789abcdef"))
	if _, err := env.app.RequestOTP(ctx, env.col, "pepper@example.com", "198.51.100.84"); err != nil {
		t.Fatalf("RequestOTP with pepper: %v", err)
	}
	item, err := env.st.GetAuthToken(ctx, collectionID(env.col), rid, authTokenTypeOTP)
	if err != nil {
		t.Fatalf("GetAuthToken: %v", err)
	}
	if strVal(item, "codeHash") == sha256Hex("13572468") || len(strVal(item, "codeHash")) != 64 {
		t.Fatalf("OTP code hash is not keyed: %v", item)
	}
}
