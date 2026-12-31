package core

import (
	"context"
	"errors"
	"testing"
)

func TestMFARuleSkipsRecordsThatDoNotMatch(t *testing.T) {
	env := newEmailTestEnv(t, AuthPolicy{})
	ctx := context.Background()
	enableOTPAndMFA(t, env, true, true, "verified = true")
	rec := env.signup(t, "mfarule@example.com", "mfarule-pass-1")

	token, _, err := env.app.AuthWithPassword(ctx, env.col, "mfarule@example.com", "mfarule-pass-1")
	if err != nil || token == "" {
		t.Fatalf("unverified password login token=%q err=%v", token, err)
	}
	if _, err := env.app.patchAuthRecord(ctx, env.col, strVal(rec, "id"), map[string]any{"verified": true}); err != nil {
		t.Fatalf("verify record: %v", err)
	}
	_, _, err = env.app.AuthWithPassword(ctx, env.col, "mfarule@example.com", "mfarule-pass-1")
	var mfaErr *MFARequiredError
	if !errors.As(err, &mfaErr) || mfaErr.MfaID == "" {
		t.Fatalf("verified password login err = %v, want MFARequiredError", err)
	}
}
