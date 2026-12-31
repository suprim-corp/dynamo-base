package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) linkExistingOAuth2Record(ctx context.Context, col map[string]any, provider string, user oauth2User, existing map[string]any) (map[string]any, error) {
	cid := collectionID(col)
	recordID := strVal(existing, "id")
	rec := existing
	if !boolVal(rec, "verified") {
		// Prevent pre-hijacking: an unverified password record with the same
		// verified provider email must lose its password, tokenKey and any
		// previously attached OAuth2 links before this identity is linked.
		password := randomString(48, tokenAlphabet)
		updated, err := a.patchAuthRecord(ctx, col, recordID, map[string]any{
			"password":        password,
			"passwordConfirm": password,
			"verified":        true,
		})
		if err != nil {
			return nil, err
		}
		a.revokeEphemeralAuthTokens(ctx, col, recordID)
		_ = a.st.DeleteOAuth2LinksForRecord(ctx, cid, recordID)
		rec = updated
	}
	linkErr := a.st.PutOAuth2LinkIfAbsent(ctx, cid, provider, user.ID, recordID)
	if linkErr == nil {
		return rec, nil
	}
	if !errors.Is(linkErr, store.ErrConflict) {
		return nil, linkErr
	}
	return a.loadOAuth2LinkedRecord(ctx, cid, provider, user.ID)
}

func (a *App) loadOAuth2LinkedRecord(ctx context.Context, collectionID, provider, subject string) (map[string]any, error) {
	link, err := a.st.GetOAuth2Link(ctx, collectionID, provider, subject)
	if err != nil {
		return nil, err
	}
	return a.st.GetRecord(ctx, collectionID, strVal(link, "recordId"))
}

func (a *App) createOAuth2Record(ctx context.Context, col map[string]any, cfg oauth2Config, provider string, user oauth2User, createData map[string]any) (map[string]any, bool, error) {
	if user.Email == "" || !user.EmailVerified {
		return nil, false, ErrOAuth2EmailRequired
	}
	body := cloneMap(createData)
	if strVal(body, "email") == "" {
		body["email"] = user.Email
	}
	applyOAuth2MappedFields(col, cfg.MappedFields, user, body)
	password := randomString(48, tokenAlphabet)
	body["password"] = password
	body["passwordConfirm"] = password
	body["verified"] = strings.EqualFold(strVal(body, "email"), user.Email) && user.EmailVerified

	created, err := a.createRecord(ctx, col, body, nil, nil, nil)
	if err != nil {
		return nil, false, err
	}
	cid := collectionID(col)
	recordID := strVal(created, "id")
	raw, err := a.st.GetRecord(ctx, cid, recordID)
	if err != nil {
		a.cleanupNewOAuth2Record(ctx, col, provider, user.ID, recordID)
		return nil, false, err
	}
	linkErr := a.st.PutOAuth2LinkIfAbsent(ctx, cid, provider, user.ID, recordID)
	if linkErr == nil {
		return raw, true, nil
	}
	// Another concurrent login linked this provider subject first. Remove the
	// duplicate record we created and use the winning record.
	a.cleanupNewOAuth2Record(ctx, col, provider, user.ID, recordID)
	if errors.Is(linkErr, store.ErrConflict) {
		winner, err := a.loadOAuth2LinkedRecord(ctx, cid, provider, user.ID)
		if err != nil {
			return nil, false, err
		}
		return winner, false, nil
	}
	return nil, false, linkErr
}

func applyOAuth2MappedFields(col map[string]any, mapped oauth2MappedFields, user oauth2User, body map[string]any) {
	assign := func(fieldName, value string) {
		if value == "" || fieldName == "" || fieldName == "id" {
			return
		}
		if _, exists := body[fieldName]; exists {
			return
		}
		if _, ok := fieldByName(col, fieldName); !ok {
			return
		}
		body[fieldName] = value
	}
	assign(mapped.ID, user.ID)
	assign(mapped.Name, user.Name)
	assign(mapped.Username, user.Username)
	assign(mapped.AvatarURL, user.AvatarURL)
}
