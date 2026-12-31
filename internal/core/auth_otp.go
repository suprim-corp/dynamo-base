package core

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) generateOTP(length int) string {
	if a.otpGenerator != nil {
		if code := a.otpGenerator(length); code != "" {
			return code
		}
	}
	return randomString(length, "0123456789")
}

func (a *App) otpCodeHash(cid, rid, otpID, code string) string {
	mac := hmac.New(sha256.New, a.otpPepper)
	_, _ = mac.Write([]byte(cid))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(rid))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(otpID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(strings.TrimSpace(code)))
	return hex.EncodeToString(mac.Sum(nil))
}

func dummyOTPValue() string {
	value, err := newAuthTokenValue(genID())
	if err != nil {
		return genID()
	}
	return value
}

func otpItemMatches(item, col, rec map[string]any, now time.Time) bool {
	if len(item) == 0 || rec == nil {
		return false
	}
	if strVal(item, "collectionId") != collectionID(col) || strVal(item, "recordId") != strVal(rec, "id") {
		return false
	}
	if strVal(item, "type") != authTokenTypeOTP || strVal(item, "tokenHash") == "" || strVal(item, "codeHash") == "" {
		return false
	}
	if strVal(item, "tokenKey") != strVal(rec, "tokenKey") {
		return false
	}
	if !strings.EqualFold(strVal(item, "email"), strVal(rec, "email")) {
		return false
	}
	expiresAt := intVal(item, "expiresAt", 0)
	return expiresAt > now.Unix()
}

// RequestOTP creates and emails a one-time password for an auth record.
// Unknown emails receive a dummy otpId without sending mail.
func (a *App) RequestOTP(ctx context.Context, col map[string]any, email, clientIP string) (string, error) {
	if !collectionIsAuth(col) {
		return "", ErrNotFound
	}
	enabled, duration, length := otpConfig(col)
	if !enabled {
		return "", &ForbiddenError{Message: "The collection is not configured to allow OTP authentication."}
	}
	if a.mail == nil {
		return "", ErrMailNotConfigured
	}
	if !a.OTPConfigured() {
		return "", ErrOTPNotConfigured
	}
	email = strings.TrimSpace(email)
	if email == "" || !emailPattern.MatchString(email) {
		return "", &ValidationError{Fields: map[string]string{"email": "Must be a valid email address."}}
	}
	if err := a.checkAuthRate("request-otp", clientIP); err != nil {
		return "", err
	}
	now := a.authNow()
	cid := collectionID(col)
	key := cooldownKey(cid, authTokenTypeOTP, strings.ToLower(email))
	rec, err := a.findAuthRecordByEmail(ctx, col, email)
	if err != nil {
		return "", err
	}
	if rec == nil {
		_, _ = a.reserveAuthCooldown(ctx, cid, authTokenTypeOTP, key, "", now)
		return dummyOTPValue(), nil
	}
	rid := strVal(rec, "id")
	existing, existingErr := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeOTP)
	if existingErr != nil && !errors.Is(existingErr, store.ErrNotFound) {
		return "", existingErr
	}
	if existingErr == nil && otpItemMatches(existing, col, rec, now) {
		lastSent := time.Unix(intVal(existing, "lastSentAt", 0), 0).UTC()
		if now.Sub(lastSent) < a.normalizedAuthPolicy().RequestCooldown {
			return strVal(existing, "otpId"), nil
		}
	}
	ok, err := a.reserveAuthCooldown(ctx, cid, authTokenTypeOTP, key, rid, now)
	if err != nil {
		return "", err
	}
	if !ok {
		if existingErr == nil && otpItemMatches(existing, col, rec, now) {
			return strVal(existing, "otpId"), nil
		}
		return dummyOTPValue(), nil
	}
	otpID, err := newAuthTokenValue(rid)
	if err != nil {
		a.clearAuthCooldown(key)
		return "", err
	}
	code := a.generateOTP(length)
	tokenHash := sha256Hex(otpID)
	expires := now.Add(time.Duration(duration) * time.Second)
	item := map[string]any{
		"collectionId": cid,
		"recordId":     rid,
		"type":         authTokenTypeOTP,
		"otpId":        otpID,
		"tokenHash":    tokenHash,
		"codeHash":     a.otpCodeHash(cid, rid, otpID, code),
		"email":        strVal(rec, "email"),
		"tokenKey":     strVal(rec, "tokenKey"),
		"etag":         newEtag(),
		"attempts":     int64(0),
		"createdAt":    now.Unix(),
		"expiresAt":    expires.Unix(),
		"lastSentAt":   now.Unix(),
	}
	if err := a.st.PutAuthToken(ctx, cid, rid, authTokenTypeOTP, item); err != nil {
		a.clearAuthCooldown(key)
		return "", err
	}
	subject, body, err := a.renderOTPEmail(col, rec, otpID, code, expires)
	if err != nil {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, tokenHash)
		a.clearAuthCooldown(key)
		return dummyOTPValue(), fmt.Errorf("%w: %v", ErrMailDelivery, err)
	}
	if err := a.mail.Send(ctx, mailer.Message{To: []string{strVal(rec, "email")}, Subject: subject, TextBody: body}); err != nil {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, tokenHash)
		a.clearAuthCooldown(key)
		return dummyOTPValue(), fmt.Errorf("%w: %v", ErrMailDelivery, err)
	}
	return otpID, nil
}

// AuthWithOTP verifies an OTP challenge and either completes a first-factor
// login, returns an MFA challenge, or completes a second-factor MFA challenge.
func (a *App) AuthWithOTP(ctx context.Context, col map[string]any, otpID, code, mfaID, clientIP string) (string, map[string]any, error) {
	if !collectionIsAuth(col) {
		return "", nil, ErrNotFound
	}
	enabled, _, _ := otpConfig(col)
	if !enabled {
		return "", nil, &ForbiddenError{Message: "The collection is not configured to allow OTP authentication."}
	}
	if !a.OTPConfigured() {
		return "", nil, ErrOTPNotConfigured
	}
	if err := a.checkAuthRate("auth-with-otp", clientIP); err != nil {
		return "", nil, err
	}
	cid := collectionID(col)
	otpID = strings.TrimSpace(otpID)
	mfaID = strings.TrimSpace(mfaID)
	failInvalid := func() error {
		if mfaID != "" {
			a.registerMFAFailure(ctx, col, mfaID)
		}
		return ErrInvalidOTP
	}
	rid, hash, err := parseAuthTokenValue(otpID)
	if err != nil || rid == "" {
		return "", nil, failInvalid()
	}
	item, err := a.st.GetAuthToken(ctx, cid, rid, authTokenTypeOTP)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", nil, failInvalid()
		}
		return "", nil, err
	}
	if strVal(item, "collectionId") != cid || strVal(item, "recordId") != rid ||
		strVal(item, "type") != authTokenTypeOTP ||
		subtle.ConstantTimeCompare([]byte(strVal(item, "tokenHash")), []byte(hash)) != 1 {
		return "", nil, failInvalid()
	}
	now := a.authNow()
	expiresAt := intVal(item, "expiresAt", 0)
	if expiresAt <= 0 || expiresAt <= now.Unix() {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, hash)
		return "", nil, failInvalid()
	}
	if int(intVal(item, "attempts", 0)) >= a.maxChallengeAttempts() {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, hash)
		return "", nil, failInvalid()
	}
	rec, err := a.st.GetRecord(ctx, cid, rid)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, hash)
			return "", nil, failInvalid()
		}
		return "", nil, err
	}
	if !otpItemMatches(item, col, rec, now) {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, hash)
		return "", nil, failInvalid()
	}
	codeHash := a.otpCodeHash(cid, rid, otpID, code)
	if subtle.ConstantTimeCompare([]byte(strVal(item, "codeHash")), []byte(codeHash)) != 1 {
		_, _ = a.bumpTokenAttempts(ctx, col, rid, authTokenTypeOTP, hash)
		return "", nil, failInvalid()
	}
	if err := a.checkAuthRule(col, rec); err != nil {
		return "", nil, err
	}
	required, err := a.mfaRequired(col, rec)
	if err != nil {
		return "", nil, err
	}
	if required && mfaID != "" {
		if _, _, err := a.loadMFAChallenge(ctx, col, rec, authMethodOTP, mfaID); err != nil {
			return "", nil, err
		}
	}
	consumed, err := a.st.ConsumeAuthToken(ctx, cid, rid, authTokenTypeOTP, hash)
	if err != nil {
		return "", nil, failInvalid()
	}
	if !boolVal(rec, "verified") && strings.EqualFold(strVal(item, "email"), strVal(rec, "email")) {
		if updated, err := a.patchAuthRecord(ctx, col, rid, map[string]any{"verified": true}); err == nil {
			rec = updated
		}
	}
	token, out, err := a.completeAuth(ctx, col, rec, authMethodOTP, mfaID)
	if err != nil {
		var mfaErr *MFARequiredError
		if !errors.As(err, &mfaErr) {
			_ = a.st.PutAuthTokenIfAbsent(ctx, cid, rid, authTokenTypeOTP, consumed)
		}
		return "", nil, err
	}
	return token, out, nil
}
