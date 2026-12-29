package core

import (
	"context"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

func passwordAuthEnabled(col map[string]any) bool {
	if pa, ok := col["passwordAuth"].(map[string]any); ok {
		if enabled, ok := pa["enabled"].(bool); ok {
			return enabled
		}
	}
	return true
}

func passwordIdentityFields(col map[string]any) []string {
	fields := []string{"email"}
	if pa, ok := col["passwordAuth"].(map[string]any); ok {
		if arr, ok := pa["identityFields"].([]any); ok {
			out := make([]string, 0, len(arr))
			for _, el := range arr {
				if s, ok := el.(string); ok && s != "" {
					out = append(out, s)
				}
			}
			if len(out) > 0 {
				fields = out
			}
		}
	}
	return fields
}

func matchesIdentity(rec map[string]any, fields []string, identity string) bool {
	for _, f := range fields {
		val := strVal(rec, f)
		if val == "" {
			continue
		}
		if f == "email" {
			if strings.EqualFold(val, identity) {
				return true
			}
		} else if val == identity {
			return true
		}
	}
	return false
}

// AuthWithPassword verifies credentials and returns a token and the presented
// auth record.
func (a *App) AuthWithPassword(ctx context.Context, col map[string]any, identity, password string) (string, map[string]any, error) {
	if !collectionIsAuth(col) {
		return "", nil, ErrNotFound
	}
	if !passwordAuthEnabled(col) {
		return "", nil, ErrAuth
	}

	records, err := a.st.ListRecords(ctx, collectionID(col))
	if err != nil {
		return "", nil, err
	}

	fields := passwordIdentityFields(col)
	var found map[string]any
	for _, rec := range records {
		if matchesIdentity(rec, fields, identity) {
			found = rec
			break
		}
	}

	hash := ""
	if found != nil {
		hash = strVal(found, "password")
	}
	if hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		if hash == "" {
			// comparable work to reduce user enumeration timing
			_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		}
		return "", nil, ErrAuth
	}

	rule := collectionRule(col, "authRule")
	if rule == nil {
		return "", nil, &ForbiddenError{Message: "Only superusers can authenticate to this collection."}
	}
	if *rule != "" {
		ok, err := filter.Match(*rule, &filter.Context{Record: found})
		if err != nil {
			return "", nil, err
		}
		if !ok {
			return "", nil, &ForbiddenError{Message: "The request doesn't satisfy the collection requirements to authenticate."}
		}
	}

	token, err := a.issueToken(col, found)
	if err != nil {
		return "", nil, err
	}
	return token, presentRecord(col, found, nil, true), nil
}

// AuthRefresh issues a new token for a valid (possibly expired) refreshable
// auth token.
func (a *App) AuthRefresh(ctx context.Context, token string) (string, map[string]any, error) {
	claims, err := parseUnverifiedClaims(token)
	if err != nil {
		return "", nil, ErrAuth
	}
	if claimString(claims, "type") != "auth" {
		return "", nil, ErrAuth
	}
	if refreshable, ok := claims["refreshable"].(bool); !ok || !refreshable {
		return "", nil, ErrAuth
	}
	cid := claimString(claims, "collectionId")
	rid := claimString(claims, "id")

	col, err := a.st.GetCollection(ctx, cid)
	if err != nil || !collectionIsAuth(col) {
		return "", nil, ErrAuth
	}
	rec, err := a.st.GetRecord(ctx, cid, rid)
	if err != nil {
		return "", nil, ErrAuth
	}
	key := signingKey(col, rec)
	if key == "" {
		return "", nil, ErrAuth
	}
	if err := verifyJWT(token, key, false); err != nil {
		return "", nil, ErrAuth
	}

	newToken, err := a.issueToken(col, rec)
	if err != nil {
		return "", nil, err
	}
	return newToken, presentRecord(col, rec, nil, true), nil
}
