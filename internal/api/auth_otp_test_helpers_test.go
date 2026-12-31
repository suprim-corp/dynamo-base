package api_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

var apiTestTOTPKey = []byte("ftotp-key-0123456789abcdef-01234")

func newOTPAPIEnv(t *testing.T, policy core.AuthPolicy) *emailAPIEnv {
	t.Helper()
	env := newEmailAPIEnv(t, policy)
	env.app.SetTOTPKey(apiTestTOTPKey)
	env.app.SetOTPPepper([]byte("0123456789abcdef0123456789abcdef"))
	env.app.SetOTPGenerator(func(int) string { return "24681357" })
	return env
}

func createAuthCollectionForAPI(t *testing.T, env *emailAPIEnv, suToken, name string, otpEnabled, mfaEnabled bool) map[string]any {
	t.Helper()
	body := map[string]any{
		"name":       name,
		"type":       "auth",
		"fields":     []any{map[string]any{"name": "name", "type": "text"}},
		"listRule":   "",
		"viewRule":   "",
		"createRule": "",
		"updateRule": "id = @request.auth.id",
		"deleteRule": "id = @request.auth.id",
	}
	if otpEnabled {
		body["otp"] = map[string]any{"enabled": true, "duration": 180, "length": 8}
	}
	if mfaEnabled {
		body["mfa"] = map[string]any{"enabled": true, "duration": 600, "rule": ""}
	}
	status, col := env.do("POST", "/api/collections", suToken, body)
	if status != http.StatusOK {
		t.Fatalf("create collection %s = %d %v", name, status, col)
	}
	return col
}

func signupAPIUser(t *testing.T, env *emailAPIEnv, collection, email, password string) string {
	t.Helper()
	status, rec := env.do("POST", "/api/collections/"+collection+"/records", "", map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"name":            "API User",
	})
	if status != http.StatusOK {
		t.Fatalf("signup %s = %d %v", email, status, rec)
	}
	id, _ := rec["id"].(string)
	return id
}

func testTOTPCode(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	secret = strings.ToUpper(strings.TrimSpace(secret))
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatalf("decode test TOTP secret: %v", err)
	}
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], uint64(at.UTC().Unix()/30))
	mac := hmac.New(sha1.New, raw)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := int(sum[offset]&0x7f)<<24 |
		int(sum[offset+1]&0xff)<<16 |
		int(sum[offset+2]&0xff)<<8 |
		int(sum[offset+3]&0xff)
	return fmt.Sprintf("%06d", value%1000000)
}
