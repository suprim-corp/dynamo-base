package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
	"github.com/suprim-corp/dynamo-base/internal/store"
)

// RequestVerification sends a verification email when the account exists and
// is not already verified. Unknown or already verified emails are accepted
// without sending mail.
func (a *App) RequestVerification(ctx context.Context, col map[string]any, email, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if a.mail == nil {
		return ErrMailNotConfigured
	}
	email = strings.TrimSpace(email)
	if email == "" || !emailPattern.MatchString(email) {
		return &ValidationError{Fields: map[string]string{"email": "Must be a valid email address."}}
	}
	if err := a.checkAuthRate("request-verification", clientIP); err != nil {
		return err
	}
	now := a.authNow()
	cid := collectionID(col)
	key := cooldownKey(cid, authTokenTypeVerification, strings.ToLower(email))
	if a.authCooldownActive(key, now) {
		return nil
	}
	rec, err := a.findAuthRecordByEmail(ctx, col, email)
	if err != nil {
		return err
	}
	if rec == nil {
		_, _ = a.reserveAuthCooldown(ctx, cid, authTokenTypeVerification, key, "", now)
		return nil
	}
	rid := strVal(rec, "id")
	if boolVal(rec, "verified") {
		_, _ = a.reserveAuthCooldown(ctx, cid, authTokenTypeVerification, key, rid, now)
		return nil
	}
	ok, err := a.reserveAuthCooldown(ctx, cid, authTokenTypeVerification, key, rid, now)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if err := a.sendAuthEmail(ctx, col, rec, authTokenTypeVerification, strVal(rec, "email"), "", mailer.KindVerification, now); err != nil {
		a.clearAuthCooldown(key)
		return err
	}
	return nil
}

// RequestPasswordReset sends a password reset email when the account exists.
// Unknown emails and disabled password auth are accepted without sending mail.
func (a *App) RequestPasswordReset(ctx context.Context, col map[string]any, email, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if a.mail == nil {
		return ErrMailNotConfigured
	}
	email = strings.TrimSpace(email)
	if email == "" || !emailPattern.MatchString(email) {
		return &ValidationError{Fields: map[string]string{"email": "Must be a valid email address."}}
	}
	if err := a.checkAuthRate("request-password-reset", clientIP); err != nil {
		return err
	}
	if !passwordAuthEnabled(col) {
		return nil
	}
	now := a.authNow()
	cid := collectionID(col)
	key := cooldownKey(cid, authTokenTypePasswordReset, strings.ToLower(email))
	if a.authCooldownActive(key, now) {
		return nil
	}
	rec, err := a.findAuthRecordByEmail(ctx, col, email)
	if err != nil {
		return err
	}
	if rec == nil {
		_, _ = a.reserveAuthCooldown(ctx, cid, authTokenTypePasswordReset, key, "", now)
		return nil
	}
	rid := strVal(rec, "id")
	ok, err := a.reserveAuthCooldown(ctx, cid, authTokenTypePasswordReset, key, rid, now)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if err := a.sendAuthEmail(ctx, col, rec, authTokenTypePasswordReset, strVal(rec, "email"), "", mailer.KindPasswordReset, now); err != nil {
		a.clearAuthCooldown(key)
		return err
	}
	return nil
}

// RequestEmailChange sends a confirmation email to newEmail for the currently
// authenticated auth record.
func (a *App) RequestEmailChange(ctx context.Context, col map[string]any, actor *Actor, newEmail, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	cid := collectionID(col)
	if actor == nil || collectionID(actor.Collection) != cid || strVal(actor.Record, "id") == "" {
		return &ForbiddenError{Message: "The request requires an authenticated record."}
	}
	if a.mail == nil {
		return ErrMailNotConfigured
	}
	newEmail = strings.TrimSpace(newEmail)
	if newEmail == "" || !emailPattern.MatchString(newEmail) {
		return &ValidationError{Fields: map[string]string{"newEmail": "Must be a valid email address."}}
	}
	if err := a.checkAuthRate("request-email-change", clientIP); err != nil {
		return err
	}
	rec, err := a.st.GetRecord(ctx, cid, strVal(actor.Record, "id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return &ForbiddenError{Message: "The request requires an authenticated record."}
		}
		return err
	}
	if strings.EqualFold(strVal(rec, "email"), newEmail) {
		return &ValidationError{Fields: map[string]string{"newEmail": "Must be different from the current email."}}
	}
	now := a.authNow()
	key := cooldownKey(cid, authTokenTypeEmailChange, strVal(rec, "id"))
	ok, err := a.reserveAuthCooldown(ctx, cid, authTokenTypeEmailChange, key, strVal(rec, "id"), now)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	probe := map[string]any{"id": strVal(rec, "id"), "email": newEmail}
	if err := a.checkUniqueAuthEmail(ctx, col, probe, strVal(rec, "id")); err != nil {
		a.clearAuthCooldown(key)
		var verr *ValidationError
		if errors.As(err, &verr) && verr.Fields["email"] != "" {
			return &ValidationError{Fields: map[string]string{"newEmail": verr.Fields["email"]}}
		}
		return err
	}
	if err := a.sendAuthEmail(ctx, col, rec, authTokenTypeEmailChange, newEmail, newEmail, mailer.KindEmailChange, now); err != nil {
		a.clearAuthCooldown(key)
		return err
	}
	return nil
}
