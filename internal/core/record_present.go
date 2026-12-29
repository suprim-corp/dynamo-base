package core

import (
	"context"
	"strings"
)

// presentRecord builds the API representation of a record: schema fields only,
// protected/hidden fields removed and the auth email gated by emailVisibility.
func presentRecord(col, rec map[string]any, actor *Actor, isOwner bool) map[string]any {
	out := make(map[string]any, len(rec)+5)
	for _, k := range []string{"id", "collectionId", "collectionName", "created", "updated"} {
		if v, ok := rec[k]; ok {
			out[k] = v
		}
	}

	auth := collectionIsAuth(col)
	super := actor.IsSuper()
	owner := isOwner || (actor != nil &&
		collectionID(actor.Collection) == collectionID(col) &&
		strVal(actor.Record, "id") == strVal(rec, "id"))

	for _, f := range collectionFields(col) {
		if f.Name == "id" {
			continue
		}
		v, ok := rec[f.Name]
		if !ok {
			continue
		}
		if f.Name == "password" || f.Name == "tokenKey" {
			continue
		}
		if f.Hidden && !super {
			continue
		}
		if auth && f.Name == "email" && !super && !owner && !boolVal(rec, "emailVisibility") {
			continue
		}
		out[f.Name] = v
	}
	return out
}

// checkUniqueAuthEmail enforces unique (case-insensitive) emails per auth
// collection. It is O(N) over collection records; an email index is a later
// optimization.
func (a *App) checkUniqueAuthEmail(ctx context.Context, col, rec map[string]any, excludeID string) error {
	if !collectionIsAuth(col) {
		return nil
	}
	email := strings.ToLower(strVal(rec, "email"))
	if email == "" {
		return nil
	}
	records, err := a.st.ListRecords(ctx, collectionID(col))
	if err != nil {
		return err
	}
	for _, other := range records {
		if strVal(other, "id") == excludeID {
			continue
		}
		if strings.ToLower(strVal(other, "email")) == email {
			return &ValidationError{Fields: map[string]string{"email": "The email is already in use."}}
		}
	}
	return nil
}
