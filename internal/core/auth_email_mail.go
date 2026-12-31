package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/mailer"
)

func newAuthTokenValue(recordID string) (string, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	id := base64.RawURLEncoding.EncodeToString([]byte(recordID))
	random := base64.RawURLEncoding.EncodeToString(secret)
	return "v1." + id + "." + random, nil
}

func parseAuthTokenValue(token string) (string, string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return "", "", ErrInvalidToken
	}
	idBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(idBytes) == 0 {
		return "", "", ErrInvalidToken
	}
	secret, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(secret) != 32 {
		return "", "", ErrInvalidToken
	}
	sum := sha256.Sum256([]byte(token))
	return string(idBytes), hex.EncodeToString(sum[:]), nil
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func actionURL(base, path, token string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = defaultAppURL
	}
	return base + path + "?token=" + url.QueryEscape(token)
}

func (a *App) renderAuthEmail(kind mailer.Kind, col, rec map[string]any, email, newEmail, token string, expires time.Time) (string, string, error) {
	templates := a.mailTemplates
	if templates == nil {
		templates = mailer.DefaultTemplates()
	}
	actionPath := actionPathVerification
	switch kind {
	case mailer.KindPasswordReset:
		actionPath = actionPathPasswordReset
	case mailer.KindEmailChange:
		actionPath = actionPathEmailChange
	}
	appName, appURL := a.runtimeAppInfo()
	data := mailer.TemplateData{
		App: mailer.AppInfo{
			Name: appName,
			URL:  appURL,
		},
		Collection: mailer.CollectionInfo{
			ID:   collectionID(col),
			Name: collectionName(col),
			Type: collectionType(col),
		},
		Record:    presentRecord(col, rec, nil, true),
		Email:     email,
		NewEmail:  newEmail,
		Token:     token,
		ActionURL: actionURL(appURL, actionPath, token),
		ExpiresAt: expires.UTC().Format(time.RFC3339),
	}
	return templates.Render(kind, data)
}

func (a *App) sendAuthEmail(ctx context.Context, col, rec map[string]any, typ, targetEmail, newEmail string, kind mailer.Kind, now time.Time) error {
	if a.mail == nil {
		return ErrMailNotConfigured
	}
	rid := strVal(rec, "id")
	if rid == "" {
		return ErrNotFound
	}
	tokenValue, err := newAuthTokenValue(rid)
	if err != nil {
		return err
	}
	hash := sha256Hex(tokenValue)
	policy := a.normalizedAuthPolicy()
	expires := now.Add(policy.TokenTTL)
	item := map[string]any{
		"collectionId": collectionID(col),
		"recordId":     rid,
		"type":         typ,
		"tokenHash":    hash,
		"email":        strVal(rec, "email"),
		"newEmail":     newEmail,
		"tokenKey":     strVal(rec, "tokenKey"),
		"createdAt":    now.Unix(),
		"expiresAt":    expires.Unix(),
		"lastSentAt":   now.Unix(),
	}
	if err := a.st.PutAuthToken(ctx, collectionID(col), rid, typ, item); err != nil {
		return err
	}
	subject, body, err := a.renderAuthEmail(kind, col, rec, targetEmail, newEmail, tokenValue, expires)
	if err != nil {
		_, _ = a.st.ConsumeAuthToken(ctx, collectionID(col), rid, typ, hash)
		return fmt.Errorf("%w: %v", ErrMailDelivery, err)
	}
	if err := a.mail.Send(ctx, mailer.Message{To: []string{targetEmail}, Subject: subject, TextBody: body}); err != nil {
		_, _ = a.st.ConsumeAuthToken(ctx, collectionID(col), rid, typ, hash)
		return fmt.Errorf("%w: %v", ErrMailDelivery, err)
	}
	return nil
}
