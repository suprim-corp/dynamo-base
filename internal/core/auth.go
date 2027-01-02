package core

import (
	"context"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var dummyPasswordHash, _ = bcrypt.GenerateFromPassword([]byte("dynamo-base-dummy-password"), bcrypt.DefaultCost)

func signingKey(col, rec map[string]any) string {
	tokenKey := strVal(rec, "tokenKey")
	if tokenKey == "" {
		return ""
	}
	secret := ""
	if at, ok := col["authToken"].(map[string]any); ok {
		secret = strVal(at, "secret")
	}
	return tokenKey + secret
}

// issueToken creates an HS256 JWT using the same signing key construction and
// claims as PocketBase (tokenKey + collection authToken.secret).
func (a *App) issueToken(col, rec map[string]any) (string, error) {
	return a.issueTokenForAuth(context.Background(), col, rec, "")
}

func (a *App) issueTokenForAuth(ctx context.Context, col, rec map[string]any, op AuthOperation) (string, error) {
	key := signingKey(col, rec)
	if key == "" {
		return "", ErrAuth
	}
	duration := int64(defaultAuthTokenDuration)
	if at, ok := col["authToken"].(map[string]any); ok {
		duration = intVal(at, "duration", defaultAuthTokenDuration)
	}
	if duration <= 0 {
		duration = defaultAuthTokenDuration
	}
	claims := jwt.MapClaims{
		"type": "auth", "id": strVal(rec, "id"), "collectionId": collectionID(col),
		"refreshable": true, "exp": time.Now().Add(time.Duration(duration) * time.Second).Unix(),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	if err != nil {
		return "", err
	}
	if op != "" {
		a.runAuthHooks(ctx, op, col, rec)
	}
	return token, nil
}

func parseUnverifiedClaims(tokenString string) (jwt.MapClaims, error) {
	claims := jwt.MapClaims{}
	if _, _, err := jwt.NewParser().ParseUnverified(tokenString, claims); err != nil {
		return nil, err
	}
	return claims, nil
}

func claimString(claims jwt.MapClaims, key string) string {
	s, _ := claims[key].(string)
	return s
}

func verifyJWT(tokenString, key string, checkExp bool) error {
	opts := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"})}
	if !checkExp {
		opts = append(opts, jwt.WithoutClaimsValidation())
	}
	_, err := jwt.Parse(tokenString, func(t *jwt.Token) (any, error) {
		return []byte(key), nil
	}, opts...)
	return err
}

// Authenticate resolves an auth token into an Actor (ErrAuth when invalid).
func (a *App) Authenticate(ctx context.Context, token string) (*Actor, error) {
	claims, err := parseUnverifiedClaims(token)
	if err != nil {
		return nil, ErrAuth
	}
	if claimString(claims, "type") != "auth" {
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
	if key == "" {
		return nil, ErrAuth
	}
	if err := verifyJWT(token, key, true); err != nil {
		return nil, ErrAuth
	}

	return &Actor{
		Record:      rec,
		Collection:  col,
		IsSuperuser: collectionName(col) == SuperusersCollection,
	}, nil
}
