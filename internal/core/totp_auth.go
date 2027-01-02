package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) loadActiveTOTP(ctx context.Context, cid, rid string) (map[string]any, error) {
	item, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTP)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidTOTP
		}
		return nil, err
	}
	if strVal(item, "collectionId") != cid || strVal(item, "recordId") != rid ||
		strVal(item, "type") != authTokenTypeTOTP || strVal(item, "encryptedSecret") == "" {
		return nil, ErrInvalidTOTP
	}
	return item, nil
}

func (a *App) verifyTOTPStep(ctx context.Context, cid, rid, code string) (string, int64, error) {
	active, err := a.loadActiveTOTP(ctx, cid, rid)
	if err != nil {
		return "", 0, err
	}
	encrypted := strVal(active, "encryptedSecret")
	plain, err := decryptTOTPSecret(a.totpKey, encrypted, totpAAD(cid, rid))
	if err != nil {
		return "", 0, ErrInvalidTOTP
	}
	step, ok := verifyTOTPSecret(string(plain), strings.TrimSpace(code), a.authNow())
	if !ok || step <= intVal(active, "lastUsedStep", 0) {
		return "", 0, ErrInvalidTOTP
	}
	return encrypted, step, nil
}

// commitTOTPStep stamps the verified step only if the secret is unchanged and
// the step is still unused, so a concurrent re-enrollment cannot inherit an
// old code's step.
func (a *App) commitTOTPStep(ctx context.Context, cid, rid, verifiedSecret string, step int64) error {
	for attempt := 0; attempt < maxIndexStateRetries; attempt++ {
		active, err := a.loadActiveTOTP(ctx, cid, rid)
		if err != nil {
			return err
		}
		if strVal(active, "encryptedSecret") != verifiedSecret || step <= intVal(active, "lastUsedStep", 0) {
			return ErrInvalidTOTP
		}
		etag := strVal(active, "etag")
		if etag == "" {
			return ErrInvalidTOTP
		}
		next := cloneMap(active)
		next["lastUsedStep"] = step
		next["etag"] = newEtag()
		err = a.st.PutAuthTokenIfEtag(ctx, cid, rid, authTokenTypeTOTP, etag, next)
		if err == nil {
			return nil
		}
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		return err
	}
	return ErrInvalidTOTP
}

// AuthWithTOTP verifies the mfaId challenge and a TOTP code. The challenge is
// consumed before the TOTP time step is stamped so a failed challenge does not
// burn an otherwise valid code.
func (a *App) AuthWithTOTP(ctx context.Context, col map[string]any, mfaID, code, clientIP string) (string, map[string]any, error) {
	if !collectionIsAuth(col) {
		return "", nil, ErrNotFound
	}
	if !a.TOTPConfigured() {
		return "", nil, ErrTOTPNotConfigured
	}
	if err := a.checkAuthRate("auth-with-totp", clientIP); err != nil {
		return "", nil, err
	}
	rid, _, err := parseAuthTokenValue(strings.TrimSpace(mfaID))
	if err != nil || rid == "" {
		return "", nil, ErrInvalidMFA
	}
	cid := collectionID(col)
	rec, err := a.st.GetRecord(ctx, cid, rid)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", nil, ErrInvalidMFA
		}
		return "", nil, err
	}
	_, challengeHash, err := a.loadMFAChallenge(ctx, col, rec, authMethodTOTP, mfaID)
	if err != nil {
		return "", nil, err
	}
	if err := a.checkAuthRule(col, rec); err != nil {
		return "", nil, err
	}
	verifiedSecret, step, err := a.verifyTOTPStep(ctx, cid, rid, code)
	if err != nil {
		if errors.Is(err, ErrInvalidTOTP) {
			_, _ = a.bumpTokenAttempts(ctx, col, rid, authTokenTypeMFA, challengeHash)
		}
		return "", nil, err
	}
	if _, err := a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeMFA, challengeHash); err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
			return "", nil, ErrInvalidMFA
		}
		return "", nil, err
	}
	if err := a.commitTOTPStep(ctx, cid, rid, verifiedSecret, step); err != nil {
		return "", nil, err
	}
	token, err := a.issueTokenForAuth(ctx, col, rec, AuthTOTP)
	if err != nil {
		return "", nil, err
	}
	return token, presentRecord(col, rec, nil, true), nil
}
