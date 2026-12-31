package api_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestTOTPEnrollmentAndMFAAPI(t *testing.T) {
	env := newOTPAPIEnv(t, core.AuthPolicy{})
	suToken := env.loginSuperuser()
	createAuthCollectionForAPI(t, env, suToken, "totp_api_users", true, false)
	email := "totp-api@example.com"
	password := "totp-api-pass-1"
	signupAPIUser(t, env, "totp_api_users", email, password)

	status, out := env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("password login = %d %v", status, out)
	}
	token, _ := out["token"].(string)

	status, out = env.do("POST", "/api/collections/totp_api_users/totp-enroll", token, map[string]any{
		"password": "wrong-password",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("enroll wrong password = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/totp_api_users/totp-enroll", token, map[string]any{
		"password": password,
	})
	if status != http.StatusOK {
		t.Fatalf("totp-enroll = %d %v", status, out)
	}
	secret, _ := out["secret"].(string)
	otpauth, _ := out["otpauthUrl"].(string)
	if secret == "" || !strings.HasPrefix(otpauth, "otpauth://totp/") || !strings.Contains(otpauth, secret) {
		t.Fatalf("totp-enroll response = %v", out)
	}

	status, out = env.do("POST", "/api/collections/totp_api_users/totp-confirm", token, map[string]any{"code": "000000"})
	if status != http.StatusBadRequest {
		t.Fatalf("totp-confirm wrong code = %d %v", status, out)
	}
	confirmCode := testTOTPCode(t, secret, env.now)
	status, out = env.do("POST", "/api/collections/totp_api_users/totp-confirm", token, map[string]any{"code": confirmCode})
	if status != http.StatusNoContent {
		t.Fatalf("totp-confirm = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/totp_api_users/totp-disable", token, map[string]any{"password": password})
	if status != http.StatusForbidden {
		t.Fatalf("old token after confirm = %d %v", status, out)
	}

	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	if status != http.StatusOK {
		t.Fatalf("login after confirm = %d %v", status, out)
	}
	status, col := env.do("PATCH", "/api/collections/totp_api_users", suToken, map[string]any{
		"mfa": map[string]any{"enabled": true, "duration": 600, "rule": ""},
	})
	if status != http.StatusOK || col["mfa"].(map[string]any)["enabled"] != true {
		t.Fatalf("enable MFA = %d %v", status, col)
	}
	env.advance(30 * time.Second)

	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	if status != http.StatusUnauthorized || out["mfaId"] == "" {
		t.Fatalf("MFA password challenge = %d %v", status, out)
	}
	mfaID, _ := out["mfaId"].(string)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-totp", "", map[string]any{
		"mfaId": mfaID, "code": "000000",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("wrong TOTP MFA = %d %v", status, out)
	}
	code := testTOTPCode(t, secret, env.now)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-totp", "", map[string]any{
		"mfaId": mfaID, "code": code,
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("TOTP MFA = %d %v", status, out)
	}
	loginToken, _ := out["token"].(string)

	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	mfaID, _ = out["mfaId"].(string)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-totp", "", map[string]any{
		"mfaId": mfaID, "code": code,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("replayed TOTP code = %d %v", status, out)
	}

	env.advance(31 * time.Second)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	mfaID, _ = out["mfaId"].(string)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-totp", "", map[string]any{
		"mfaId": mfaID, "code": testTOTPCode(t, secret, env.now),
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("fresh TOTP MFA = %d %v", status, out)
	}
	loginToken, _ = out["token"].(string)

	status, out = env.do("POST", "/api/collections/totp_api_users/totp-disable", loginToken, map[string]any{
		"password": "wrong-password",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("totp-disable wrong password = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/totp_api_users/totp-disable", loginToken, map[string]any{
		"password": password,
	})
	if status != http.StatusNoContent {
		t.Fatalf("totp-disable = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	mfaID, _ = out["mfaId"].(string)
	status, out = env.do("POST", "/api/collections/totp_api_users/auth-with-totp", "", map[string]any{
		"mfaId": mfaID, "code": testTOTPCode(t, secret, env.now),
	})
	if status != http.StatusBadRequest {
		t.Fatalf("TOTP after disable = %d %v", status, out)
	}
}

func TestTOTPNotConfiguredAPI(t *testing.T) {
	env := newEmailAPIEnv(t, core.AuthPolicy{})
	suToken := env.loginSuperuser()
	createAuthCollectionForAPI(t, env, suToken, "totp_nokey_users", true, false)
	email := "totp-nokey@example.com"
	password := "totp-nokey-pass-1"
	signupAPIUser(t, env, "totp_nokey_users", email, password)
	status, out := env.do("POST", "/api/collections/totp_nokey_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("login = %d %v", status, out)
	}
	token, _ := out["token"].(string)
	status, out = env.do("POST", "/api/collections/totp_nokey_users/totp-enroll", token, map[string]any{"password": password})
	if status != http.StatusServiceUnavailable || fmt.Sprint(out["message"]) != "TOTP is not configured." {
		t.Fatalf("totp-enroll without key = %d %v", status, out)
	}
}
