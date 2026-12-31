package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const totpPendingTTL = 10 * time.Minute

func totpAAD(collectionID, recordID string) string {
	return collectionID + "\x00" + recordID
}

func totpPendingHash(recordID string) string {
	return sha256Hex("totp_pending:" + recordID)
}

func (a *App) loadTOTPActorRecord(ctx context.Context, col map[string]any, actor *Actor) (map[string]any, error) {
	if !collectionIsAuth(col) {
		return nil, ErrNotFound
	}
	cid := collectionID(col)
	if actor == nil || collectionID(actor.Collection) != cid || strVal(actor.Record, "id") == "" {
		return nil, &ForbiddenError{Message: "The request requires an authenticated record."}
	}
	rec, err := a.st.GetRecord(ctx, cid, strVal(actor.Record, "id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, &ForbiddenError{Message: "The request requires an authenticated record."}
		}
		return nil, err
	}
	return rec, nil
}

func verifyCurrentPassword(rec map[string]any, password string) error {
	hash := strVal(rec, "password")
	if hash == "" || password == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return &ValidationError{Fields: map[string]string{"password": "Invalid password."}}
	}
	return nil
}

// EnrollTOTP starts TOTP enrollment for the authenticated record. It returns
// the base32 secret and provisioning URI once; only encrypted secret material
// is stored at rest.
func (a *App) EnrollTOTP(ctx context.Context, col map[string]any, actor *Actor, password, clientIP string) (string, string, error) {
	if !collectionIsAuth(col) {
		return "", "", ErrNotFound
	}
	if !a.TOTPConfigured() {
		return "", "", ErrTOTPNotConfigured
	}
	rec, err := a.loadTOTPActorRecord(ctx, col, actor)
	if err != nil {
		return "", "", err
	}
	if err := a.checkAuthRate("totp-enroll", clientIP); err != nil {
		return "", "", err
	}
	if err := verifyCurrentPassword(rec, password); err != nil {
		return "", "", err
	}
	cid := collectionID(col)
	rid := strVal(rec, "id")
	if _, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTP); err == nil {
		return "", "", &ValidationError{Fields: map[string]string{"totp": "TOTP is already enabled."}}
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", "", err
	}
	secret, err := generateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	encrypted, err := encryptTOTPSecret(a.totpKey, []byte(secret), totpAAD(cid, rid))
	if err != nil {
		return "", "", err
	}
	now := a.authNow()
	item := map[string]any{
		"collectionId":    cid,
		"recordId":        rid,
		"type":            authTokenTypeTOTPPending,
		"tokenHash":       totpPendingHash(rid),
		"encryptedSecret": encrypted,
		"tokenKey":        strVal(rec, "tokenKey"),
		"etag":            newEtag(),
		"attempts":        int64(0),
		"createdAt":       now.Unix(),
		"expiresAt":       now.Add(totpPendingTTL).Unix(),
	}
	if err := a.st.PutAuthToken(ctx, cid, rid, authTokenTypeTOTPPending, item); err != nil {
		return "", "", err
	}
	issuer, _ := a.runtimeAppInfo()
	if strings.TrimSpace(issuer) == "" {
		issuer = defaultAppName
	}
	account := strVal(rec, "email")
	if account == "" {
		account = rid
	}
	return secret, totpProvisioningURL(issuer, account, secret), nil
}

// ConfirmTOTP verifies a code from the pending enrollment, stores the secret
// encrypted and rotates tokenKey to revoke existing sessions.
func (a *App) ConfirmTOTP(ctx context.Context, col map[string]any, actor *Actor, code, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if !a.TOTPConfigured() {
		return ErrTOTPNotConfigured
	}
	rec, err := a.loadTOTPActorRecord(ctx, col, actor)
	if err != nil {
		return err
	}
	if err := a.checkAuthRate("totp-confirm", clientIP); err != nil {
		return err
	}
	cid := collectionID(col)
	rid := strVal(rec, "id")
	pending, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTPPending)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrInvalidTOTP
		}
		return err
	}
	now := a.authNow()
	if strVal(pending, "collectionId") != cid || strVal(pending, "recordId") != rid ||
		strVal(pending, "type") != authTokenTypeTOTPPending ||
		strVal(pending, "tokenKey") != strVal(rec, "tokenKey") ||
		intVal(pending, "expiresAt", 0) <= now.Unix() ||
		int(intVal(pending, "attempts", 0)) >= a.maxChallengeAttempts() {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeTOTPPending, totpPendingHash(rid))
		return ErrInvalidTOTP
	}
	plain, err := decryptTOTPSecret(a.totpKey, strVal(pending, "encryptedSecret"), totpAAD(cid, rid))
	if err != nil {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeTOTPPending, totpPendingHash(rid))
		return ErrInvalidTOTP
	}
	step, ok := verifyTOTPSecret(string(plain), code, now)
	if !ok {
		_, _ = a.bumpTokenAttempts(ctx, col, rid, authTokenTypeTOTPPending, totpPendingHash(rid))
		return ErrInvalidTOTP
	}
	if _, err := a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeTOTPPending, totpPendingHash(rid)); err != nil {
		return ErrInvalidTOTP
	}
	if _, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTP); err == nil {
		return &ValidationError{Fields: map[string]string{"totp": "TOTP is already enabled."}}
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	active := map[string]any{
		"collectionId":    cid,
		"recordId":        rid,
		"type":            authTokenTypeTOTP,
		"encryptedSecret": strVal(pending, "encryptedSecret"),
		"etag":            newEtag(),
		"lastUsedStep":    step,
		"createdAt":       now.Unix(),
		"confirmedAt":     now.Unix(),
	}
	if err := a.st.PutAuthToken(ctx, cid, rid, authTokenTypeTOTP, active); err != nil {
		return err
	}
	if _, err := a.patchAuthRecord(ctx, col, rid, map[string]any{"tokenKey": genTokenKey()}); err != nil {
		_ = a.st.DeleteAuthToken(ctx, cid, rid, authTokenTypeTOTP)
		return err
	}
	a.revokeEphemeralAuthTokens(ctx, col, rid)
	return nil
}

// DisableTOTP removes the enrolled TOTP secret after password confirmation and
// rotates tokenKey so existing sessions must authenticate again.
func (a *App) DisableTOTP(ctx context.Context, col map[string]any, actor *Actor, password, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	rec, err := a.loadTOTPActorRecord(ctx, col, actor)
	if err != nil {
		return err
	}
	if err := a.checkAuthRate("totp-disable", clientIP); err != nil {
		return err
	}
	if err := verifyCurrentPassword(rec, password); err != nil {
		return err
	}
	cid := collectionID(col)
	rid := strVal(rec, "id")
	_, activeErr := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTP)
	_, pendingErr := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeTOTPPending)
	if activeErr != nil && !errors.Is(activeErr, store.ErrNotFound) {
		return activeErr
	}
	if pendingErr != nil && !errors.Is(pendingErr, store.ErrNotFound) {
		return pendingErr
	}
	active := activeErr == nil
	pending := pendingErr == nil
	if !active && !pending {
		return nil
	}
	if _, err := a.patchAuthRecord(ctx, col, rid, map[string]any{"tokenKey": genTokenKey()}); err != nil {
		return err
	}
	if active {
		if err := a.st.DeleteAuthToken(ctx, cid, rid, authTokenTypeTOTP); err != nil {
			return err
		}
	}
	if pending {
		if err := a.st.DeleteAuthToken(ctx, cid, rid, authTokenTypeTOTPPending); err != nil {
			return err
		}
	}
	a.revokeEphemeralAuthTokens(ctx, col, rid)
	return nil
}
