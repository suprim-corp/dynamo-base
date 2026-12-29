package core

import (
	"context"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const defaultFileTokenDuration = 3600

// IssueFileToken creates a short-lived token that identifies the authenticated
// auth record for private file downloads.
func (a *App) IssueFileToken(actor *Actor) (string, error) {
	if actor == nil || actor.Record == nil || actor.Collection == nil || !collectionIsAuth(actor.Collection) {
		return "", ErrForbidden
	}
	key := signingKey(actor.Collection, actor.Record)
	if key == "" {
		return "", ErrAuth
	}
	claims := jwt.MapClaims{
		"type":         "file",
		"id":           strVal(actor.Record, "id"),
		"collectionId": collectionID(actor.Collection),
		"exp":          time.Now().Add(defaultFileTokenDuration * time.Second).Unix(),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
}

// AuthenticateFileToken verifies a private file token and loads its actor.
func (a *App) AuthenticateFileToken(ctx context.Context, token string) (*Actor, error) {
	claims, err := parseUnverifiedClaims(token)
	if err != nil || claimString(claims, "type") != "file" {
		return nil, ErrAuth
	}
	cid := claimString(claims, "collectionId")
	rid := claimString(claims, "id")
	if cid == "" || rid == "" {
		return nil, ErrAuth
	}
	col, err := a.st.GetCollection(ctx, cid)
	if err != nil || !collectionIsAuth(col) {
		return nil, ErrAuth
	}
	rec, err := a.st.GetRecord(ctx, cid, rid)
	if err != nil {
		return nil, ErrAuth
	}
	key := signingKey(col, rec)
	if key == "" || verifyJWT(token, key, true) != nil {
		return nil, ErrAuth
	}
	return &Actor{
		Record:      rec,
		Collection:  col,
		IsSuperuser: collectionName(col) == SuperusersCollection,
	}, nil
}
