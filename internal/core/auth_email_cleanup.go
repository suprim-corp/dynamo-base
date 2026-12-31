package core

import "context"

func (a *App) deleteAuthTokensForRecord(ctx context.Context, col map[string]any, recordID string) {
	if !collectionIsAuth(col) || recordID == "" {
		return
	}
	cid := collectionID(col)
	for _, typ := range []string{authTokenTypeVerification, authTokenTypePasswordReset, authTokenTypeEmailChange} {
		_ = a.st.DeleteAuthToken(ctx, cid, recordID, typ)
	}
}
