package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/filter"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	authMethodPassword = "password"
	authMethodOTP      = "otp"
	authMethodTOTP     = "totp"
	authMethodOAuth2   = "oauth2"

	authTokenTypeOTP         = "otp"
	authTokenTypeMFA         = "mfa"
	authTokenTypeTOTP        = "totp"
	authTokenTypeTOTPPending = "totp_pending"
)

func (a *App) checkAuthRule(col, rec map[string]any) error {
	rule := collectionRule(col, "authRule")
	if rule == nil {
		return &ForbiddenError{Message: "Only superusers can authenticate to this collection."}
	}
	if *rule == "" {
		return nil
	}
	ok, err := filter.Match(*rule, &filter.Context{Record: rec})
	if err != nil {
		return err
	}
	if !ok {
		return &ForbiddenError{Message: "The request doesn't satisfy the collection requirements to authenticate."}
	}
	return nil
}

func (a *App) mfaRequired(col, rec map[string]any) (bool, error) {
	enabled, _, rule := mfaConfig(col)
	if !enabled {
		return false, nil
	}
	if rule == "" {
		return true, nil
	}
	ok, err := filter.Match(rule, &filter.Context{Record: rec})
	if err != nil {
		return false, err
	}
	return ok, nil
}

// completeAuth checks the auth rule, handles MFA challenge creation/consumption
// and issues the final auth token and presented record.
func (a *App) completeAuth(ctx context.Context, col, rec map[string]any, method, mfaID string) (string, map[string]any, error) {
	if err := a.checkAuthRule(col, rec); err != nil {
		return "", nil, err
	}
	required, err := a.mfaRequired(col, rec)
	if err != nil {
		return "", nil, err
	}
	if !required {
		token, err := a.issueTokenForAuth(ctx, col, rec, AuthOperation(method))
		if err != nil {
			return "", nil, err
		}
		return token, presentRecord(col, rec, nil, true), nil
	}
	mfaID = strings.TrimSpace(mfaID)
	if mfaID == "" {
		id, err := a.createMFAChallenge(ctx, col, rec, method)
		if err != nil {
			return "", nil, err
		}
		return "", nil, &MFARequiredError{MfaID: id}
	}
	if err := a.consumeMFAChallenge(ctx, col, rec, method, mfaID); err != nil {
		return "", nil, err
	}
	token, err := a.issueTokenForAuth(ctx, col, rec, AuthOperation(method))
	if err != nil {
		return "", nil, err
	}
	return token, presentRecord(col, rec, nil, true), nil
}

func newEtag() string {
	return randomString(32, tokenAlphabet)
}

func (a *App) createMFAChallenge(ctx context.Context, col, rec map[string]any, method string) (string, error) {
	rid := strVal(rec, "id")
	if rid == "" {
		return "", ErrNotFound
	}
	mfaID, err := newAuthTokenValue(rid)
	if err != nil {
		return "", err
	}
	_, duration, _ := mfaConfig(col)
	now := a.authNow()
	item := map[string]any{
		"collectionId": collectionID(col),
		"recordId":     rid,
		"type":         authTokenTypeMFA,
		"tokenHash":    sha256Hex(mfaID),
		"method":       method,
		"etag":         newEtag(),
		"attempts":     int64(0),
		"createdAt":    now.Unix(),
		"expiresAt":    now.Add(time.Duration(duration) * time.Second).Unix(),
	}
	if err := a.st.PutAuthToken(ctx, collectionID(col), rid, authTokenTypeMFA, item); err != nil {
		return "", err
	}
	return mfaID, nil
}

func (a *App) loadMFAChallenge(ctx context.Context, col, rec map[string]any, currentMethod, mfaID string) (map[string]any, string, error) {
	rid := strVal(rec, "id")
	parsedRID, hash, err := parseAuthTokenValue(strings.TrimSpace(mfaID))
	if err != nil || parsedRID == "" || parsedRID != rid {
		return nil, "", ErrInvalidMFA
	}
	item, err := a.st.GetAuthToken(ctx, collectionID(col), rid, authTokenTypeMFA)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, "", ErrInvalidMFA
		}
		return nil, "", err
	}
	if strVal(item, "collectionId") != collectionID(col) || strVal(item, "recordId") != rid ||
		strVal(item, "type") != authTokenTypeMFA || strVal(item, "tokenHash") != hash {
		return nil, "", ErrInvalidMFA
	}
	expiresAt := intVal(item, "expiresAt", 0)
	if expiresAt <= 0 || !a.authNow().Before(time.Unix(expiresAt, 0).UTC()) {
		_, _ = a.st.ConsumeAuthToken(ctx, collectionID(col), rid, authTokenTypeMFA, hash)
		return nil, "", ErrInvalidMFA
	}
	if int(intVal(item, "attempts", 0)) >= a.maxChallengeAttempts() {
		_, _ = a.st.ConsumeAuthToken(ctx, collectionID(col), rid, authTokenTypeMFA, hash)
		return nil, "", ErrInvalidMFA
	}
	if strVal(item, "method") != "" && strVal(item, "method") == currentMethod {
		return nil, "", ErrMFADifferentMethod
	}
	return item, hash, nil
}

func (a *App) registerMFAFailure(ctx context.Context, col map[string]any, mfaID string) {
	mfaID = strings.TrimSpace(mfaID)
	if mfaID == "" {
		return
	}
	rid, hash, err := parseAuthTokenValue(mfaID)
	if err != nil || rid == "" {
		return
	}
	cid := collectionID(col)
	item, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeMFA)
	if err != nil {
		return
	}
	if strVal(item, "collectionId") != cid || strVal(item, "recordId") != rid ||
		strVal(item, "type") != authTokenTypeMFA || strVal(item, "tokenHash") != hash {
		return
	}
	_, _ = a.bumpTokenAttempts(ctx, col, rid, authTokenTypeMFA, hash)
}

func (a *App) consumeMFAChallenge(ctx context.Context, col, rec map[string]any, currentMethod, mfaID string) error {
	_, hash, err := a.loadMFAChallenge(ctx, col, rec, currentMethod, mfaID)
	if err != nil {
		return err
	}
	_, err = a.st.ConsumeAuthToken(ctx, collectionID(col), strVal(rec, "id"), authTokenTypeMFA, hash)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict) {
			return ErrInvalidMFA
		}
		return err
	}
	return nil
}

func (a *App) patchAuthRecord(ctx context.Context, col map[string]any, id string, body map[string]any) (map[string]any, error) {
	working := col
	cid := collectionID(col)
	for attempt := 0; ; attempt++ {
		existing, rev, err := a.st.GetRecordWithRev(ctx, cid, id)
		if err != nil {
			return nil, err
		}
		rec, err := buildRecord(working, existing, body, false)
		if err != nil {
			return nil, err
		}
		if err := a.validateRecordForWrite(ctx, working, rec, id); err != nil {
			return nil, err
		}
		err = a.st.PutRecordIfRev(ctx, cid, existing, rec, recordIndexState(working), rev)
		if err == nil {
			if collectionIsAuth(working) {
				a.realtime.syncAuthRecord(working, "update", rec)
			}
			return rec, nil
		}
		if errors.Is(err, store.ErrRecordModified) && attempt < maxRecordWriteRetries {
			continue
		}
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxRecordWriteRetries {
			working, err = a.st.GetCollection(ctx, cid)
			if err != nil {
				return nil, err
			}
			continue
		}
		if errors.Is(err, store.ErrIndexValueTooLarge) || errors.Is(err, store.ErrUnsupportedIndexValue) {
			return nil, indexValidationError(err)
		}
		return nil, err
	}
}
