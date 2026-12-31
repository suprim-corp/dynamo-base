package core

import (
	"context"
	"errors"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) bumpTokenAttempts(ctx context.Context, col map[string]any, rid, typ, tokenHash string) (int, error) {
	cid := collectionID(col)
	maxAttempts := a.maxChallengeAttempts()
	for attempt := 0; attempt < maxIndexStateRetries; attempt++ {
		item, err := a.st.GetAuthToken(ctx, cid, rid, typ)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return maxAttempts, nil
			}
			return 0, err
		}
		if strVal(item, "tokenHash") != tokenHash {
			return maxAttempts, nil
		}
		etag := strVal(item, "etag")
		if etag == "" {
			return 0, store.ErrConflict
		}
		attempts := int(intVal(item, "attempts", 0)) + 1
		if attempts >= maxAttempts {
			_, err := a.st.ConsumeAuthToken(ctx, cid, rid, typ, tokenHash)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return attempts, err
			}
			return attempts, nil
		}
		next := cloneMap(item)
		next["attempts"] = int64(attempts)
		next["etag"] = newEtag()
		err = a.st.PutAuthTokenIfEtag(ctx, cid, rid, typ, etag, next)
		if err == nil {
			return attempts, nil
		}
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		return 0, err
	}
	return 0, store.ErrConflict
}

func (a *App) deleteAuthTokensForRecord(ctx context.Context, col map[string]any, recordID string) {
	if !collectionIsAuth(col) || recordID == "" {
		return
	}
	cid := collectionID(col)
	for _, typ := range []string{
		authTokenTypeVerification,
		authTokenTypePasswordReset,
		authTokenTypeEmailChange,
		authTokenTypeOTP,
		authTokenTypeMFA,
		authTokenTypeTOTP,
		authTokenTypeTOTPPending,
	} {
		_ = a.st.DeleteAuthToken(ctx, cid, recordID, typ)
	}
}

// revokeEphemeralAuthTokens deletes short-lived challenges and email tokens
// without removing an enrolled TOTP secret.
func (a *App) revokeEphemeralAuthTokens(ctx context.Context, col map[string]any, recordID string) {
	if !collectionIsAuth(col) || recordID == "" {
		return
	}
	cid := collectionID(col)
	for _, typ := range []string{
		authTokenTypeVerification,
		authTokenTypePasswordReset,
		authTokenTypeEmailChange,
		authTokenTypeOTP,
		authTokenTypeMFA,
		authTokenTypeTOTPPending,
	} {
		_ = a.st.DeleteAuthToken(ctx, cid, recordID, typ)
	}
}
