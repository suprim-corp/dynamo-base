package core

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

func (a *App) authTokenForConfirm(ctx context.Context, col map[string]any, typ, token string, now time.Time) (string, string, map[string]any, error) {
	rid, hash, err := parseAuthTokenValue(token)
	if err != nil {
		return "", "", nil, ErrInvalidToken
	}
	cid := collectionID(col)
	tok, err := a.st.GetAuthToken(ctx, cid, rid, typ)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "", "", nil, ErrInvalidToken
		}
		return "", "", nil, err
	}
	if strVal(tok, "collectionId") != cid || strVal(tok, "recordId") != rid || strVal(tok, "type") != typ {
		return "", "", nil, ErrInvalidToken
	}
	if subtle.ConstantTimeCompare([]byte(strVal(tok, "tokenHash")), []byte(hash)) != 1 {
		return "", "", nil, ErrInvalidToken
	}
	expiresAt := intVal(tok, "expiresAt", 0)
	if expiresAt <= 0 || !now.Before(time.Unix(expiresAt, 0).UTC()) {
		_, _ = a.st.ConsumeAuthToken(ctx, cid, rid, typ, hash)
		return "", "", nil, ErrInvalidToken
	}
	return rid, hash, tok, nil
}

func tokenMatchesRecord(tok, rec map[string]any) bool {
	if strVal(tok, "tokenKey") == "" || strVal(tok, "tokenKey") != strVal(rec, "tokenKey") {
		return false
	}
	return strings.EqualFold(strVal(tok, "email"), strVal(rec, "email"))
}

func (a *App) rejectAuthToken(ctx context.Context, col map[string]any, rid, typ, hash string) error {
	_, _ = a.st.ConsumeAuthToken(ctx, collectionID(col), rid, typ, hash)
	return ErrInvalidToken
}

func (a *App) loadAuthTokenRecord(ctx context.Context, col map[string]any, typ, token string, now time.Time) (map[string]any, map[string]any, string, string, string, error) {
	rid, hash, tok, err := a.authTokenForConfirm(ctx, col, typ, token, now)
	if err != nil {
		return nil, nil, "", "", "", err
	}
	rec, rev, err := a.st.GetRecordWithRev(ctx, collectionID(col), rid)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, "", "", "", a.rejectAuthToken(ctx, col, rid, typ, hash)
		}
		return nil, nil, "", "", "", err
	}
	if !tokenMatchesRecord(tok, rec) {
		return nil, nil, "", "", "", a.rejectAuthToken(ctx, col, rid, typ, hash)
	}
	return rec, tok, rid, hash, rev, nil
}

func (a *App) consumeAuthToken(ctx context.Context, col map[string]any, rid, typ, hash string) (map[string]any, error) {
	tok, err := a.st.ConsumeAuthToken(ctx, collectionID(col), rid, typ, hash)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	return tok, err
}

func (a *App) applyConfirmedAuthChange(ctx context.Context, col map[string]any, existing map[string]any, rev string, body map[string]any, tok map[string]any, consume func() (map[string]any, error)) (map[string]any, error) {
	workingCol := col
	cid := collectionID(col)
	existingID := strVal(existing, "id")
	var consumedToken map[string]any
	consumed := false
	restore := func() {
		if !consumed || consumedToken == nil {
			return
		}
		current, _, err := a.st.GetRecordWithRev(ctx, cid, existingID)
		if err != nil || !tokenMatchesRecord(consumedToken, current) {
			return
		}
		typ := strVal(consumedToken, "type")
		_ = a.st.PutAuthTokenIfAbsent(ctx, cid, existingID, typ, consumedToken)
	}
	fail := func(err error) (map[string]any, error) {
		restore()
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		if !tokenMatchesRecord(tok, existing) {
			return fail(ErrInvalidToken)
		}
		rec, err := buildRecord(workingCol, existing, body, false)
		if err != nil {
			return fail(err)
		}
		if err := a.validateRecordForWrite(ctx, workingCol, rec, existingID); err != nil {
			return fail(err)
		}
		if attempt == 0 {
			consumedToken, err = consume()
			if err != nil {
				return nil, err
			}
			consumed = true
		}
		err = a.st.PutRecordIfRev(ctx, cid, existing, rec, recordIndexState(workingCol), rev)
		if err == nil {
			if collectionIsAuth(workingCol) {
				if strVal(existing, "tokenKey") != strVal(rec, "tokenKey") {
					a.revokeEphemeralAuthTokens(ctx, workingCol, existingID)
				}
				a.realtime.syncAuthRecord(workingCol, "update", rec)
			}
			return rec, nil
		}
		if errors.Is(err, store.ErrRecordModified) && attempt < maxRecordWriteRetries {
			existing, rev, err = a.st.GetRecordWithRev(ctx, cid, existingID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return fail(ErrInvalidToken)
				}
				return fail(err)
			}
			continue
		}
		if errors.Is(err, store.ErrIndexStateChanged) && attempt < maxIndexStateRetries {
			refreshed, err := a.st.GetCollection(ctx, cid)
			if err != nil {
				return fail(err)
			}
			workingCol = refreshed
			existing, rev, err = a.st.GetRecordWithRev(ctx, cid, existingID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return fail(ErrInvalidToken)
				}
				return fail(err)
			}
			continue
		}
		if errors.Is(err, store.ErrIndexValueTooLarge) || errors.Is(err, store.ErrUnsupportedIndexValue) {
			return fail(indexValidationError(err))
		}
		return fail(err)
	}
}
