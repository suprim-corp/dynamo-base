package core

import (
	"context"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// ConfirmVerification consumes a verification token and marks the record
// verified.
func (a *App) ConfirmVerification(ctx context.Context, col map[string]any, token, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if err := a.checkAuthRate("confirm-verification", clientIP); err != nil {
		return err
	}
	rec, tok, rid, hash, rev, err := a.loadAuthTokenRecord(ctx, col, authTokenTypeVerification, token, a.authNow())
	if err != nil {
		return err
	}
	_, err = a.applyConfirmedAuthChange(ctx, col, rec, rev, map[string]any{"verified": true}, tok, func() (map[string]any, error) {
		return a.consumeAuthToken(ctx, col, rid, authTokenTypeVerification, hash)
	})
	return err
}

// ConfirmPasswordReset consumes a reset token and replaces the record
// password, rotating tokenKey and revoking existing sessions.
func (a *App) ConfirmPasswordReset(ctx context.Context, col map[string]any, token, password, passwordConfirm, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if err := a.checkAuthRate("confirm-password-reset", clientIP); err != nil {
		return err
	}
	if !passwordAuthEnabled(col) {
		return ErrInvalidToken
	}
	rec, tok, rid, hash, rev, err := a.loadAuthTokenRecord(ctx, col, authTokenTypePasswordReset, token, a.authNow())
	if err != nil {
		return err
	}
	if password == "" {
		return &ValidationError{Fields: map[string]string{"password": "Cannot be blank."}}
	}
	body := map[string]any{"password": password, "passwordConfirm": passwordConfirm}
	_, err = a.applyConfirmedAuthChange(ctx, col, rec, rev, body, tok, func() (map[string]any, error) {
		return a.consumeAuthToken(ctx, col, rid, authTokenTypePasswordReset, hash)
	})
	return err
}

// ConfirmEmailChange consumes an email-change token after checking the
// current password and replaces the record email. tokenKey rotates and old
// sessions are revoked.
func (a *App) ConfirmEmailChange(ctx context.Context, col map[string]any, token, password, clientIP string) error {
	if !collectionIsAuth(col) {
		return ErrNotFound
	}
	if err := a.checkAuthRate("confirm-email-change", clientIP); err != nil {
		return err
	}
	rec, tok, rid, hash, rev, err := a.loadAuthTokenRecord(ctx, col, authTokenTypeEmailChange, token, a.authNow())
	if err != nil {
		return err
	}
	hashStored := strVal(rec, "password")
	if hashStored == "" || password == "" || bcrypt.CompareHashAndPassword([]byte(hashStored), []byte(password)) != nil {
		return &ValidationError{Fields: map[string]string{"password": "Invalid password."}}
	}
	newEmail := strings.TrimSpace(strVal(tok, "newEmail"))
	if newEmail == "" || !emailPattern.MatchString(newEmail) {
		return a.rejectAuthToken(ctx, col, rid, authTokenTypeEmailChange, hash)
	}
	if strings.EqualFold(newEmail, strVal(rec, "email")) {
		return a.rejectAuthToken(ctx, col, rid, authTokenTypeEmailChange, hash)
	}
	body := map[string]any{"email": newEmail, "verified": true}
	_, err = a.applyConfirmedAuthChange(ctx, col, rec, rev, body, tok, func() (map[string]any, error) {
		return a.consumeAuthToken(ctx, col, rid, authTokenTypeEmailChange, hash)
	})
	return err
}
