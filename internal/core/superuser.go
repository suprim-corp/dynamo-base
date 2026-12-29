package core

import (
	"context"
	"errors"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

// EnsureSuperusersCollection creates the built-in `_superusers` auth
// collection when it does not exist yet.
func (a *App) EnsureSuperusersCollection(ctx context.Context) (map[string]any, error) {
	col, err := a.st.GetCollection(ctx, SuperusersCollection)
	if err == nil {
		return col, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}

	now := nowString()
	col = map[string]any{
		"id":         genID(),
		"name":       SuperusersCollection,
		"type":       CollectionTypeAuth,
		"system":     true,
		"created":    now,
		"updated":    now,
		"indexes":    []any{},
		"listRule":   nil,
		"viewRule":   nil,
		"createRule": nil,
		"updateRule": nil,
		"deleteRule": nil,
	}
	if err := ensureSystemFields(col); err != nil {
		return nil, err
	}
	applyAuthDefaults(col)
	if err := validateCollection(col); err != nil {
		return nil, err
	}
	col["indexGen"] = genID()
	col["indexSig"] = indexSignature(col)

	if err := a.st.CreateCollection(ctx, col); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return a.st.GetCollection(ctx, SuperusersCollection)
		}
		return nil, err
	}
	return col, nil
}

// UpsertSuperuser creates or updates a `_superusers` record.
func (a *App) UpsertSuperuser(ctx context.Context, email, password string) (map[string]any, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !emailPattern.MatchString(email) {
		return nil, &ValidationError{Fields: map[string]string{"email": "Must be a valid email address."}}
	}
	if password == "" {
		return nil, &ValidationError{Fields: map[string]string{"password": "Cannot be blank."}}
	}

	col, err := a.EnsureSuperusersCollection(ctx)
	if err != nil {
		return nil, err
	}

	records, err := a.st.ListRecords(ctx, collectionID(col))
	if err != nil {
		return nil, err
	}
	var existing map[string]any
	for _, rec := range records {
		if strings.EqualFold(strVal(rec, "email"), email) {
			existing = rec
			break
		}
	}

	if existing != nil {
		body := map[string]any{"password": password, "passwordConfirm": password}
		rec, err := buildRecord(col, existing, body, false)
		if err != nil {
			return nil, err
		}
		if err := a.st.PutRecord(ctx, collectionID(col), existing, rec, recordIndexState(col)); err != nil {
			return nil, err
		}
		a.realtime.syncAuthRecord(col, "update", rec)
		return presentRecord(col, rec, nil, true), nil
	}

	body := map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"verified":        true,
		"emailVisibility": true,
	}
	rec, err := buildRecord(col, nil, body, true)
	if err != nil {
		return nil, err
	}
	if err := a.st.CreateRecord(ctx, collectionID(col), rec, recordIndexState(col)); err != nil {
		return nil, err
	}
	return presentRecord(col, rec, nil, true), nil
}
