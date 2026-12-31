package api_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func TestAuthMethodsAndOTPAPI(t *testing.T) {
	env := newOTPAPIEnv(t, core.AuthPolicy{})
	suToken := env.loginSuperuser()
	col := createAuthCollectionForAPI(t, env, suToken, "otp_api_users", true, false)
	if _, ok := col["otp"].(map[string]any); !ok {
		t.Fatalf("collection missing otp config: %v", col)
	}
	status, methods := env.do("GET", "/api/collections/otp_api_users/auth-methods", "", nil)
	if status != http.StatusOK ||
		methods["otp"].(map[string]any)["enabled"] != true ||
		fmt.Sprint(methods["otp"].(map[string]any)["duration"]) != "180" ||
		methods["password"].(map[string]any)["enabled"] != true {
		t.Fatalf("auth-methods = %d %v", status, methods)
	}
	email := "otp-api@example.com"
	uid := signupAPIUser(t, env, "otp_api_users", email, "otp-api-pass-1")

	status, out := env.do("POST", "/api/collections/otp_api_users/request-otp", "", map[string]any{
		"email": "missing@example.com",
	})
	if status != http.StatusOK || out["otpId"] == "" {
		t.Fatalf("unknown request-otp = %d %v", status, out)
	}
	if len(env.mail.Messages()) != 0 {
		t.Fatal("unknown email must not send OTP mail")
	}

	status, out = env.do("POST", "/api/collections/otp_api_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusOK {
		t.Fatalf("request-otp = %d %v", status, out)
	}
	otpID, _ := out["otpId"].(string)
	msg := env.lastMail(t)
	if msg.To[0] != email || !strings.Contains(msg.TextBody, "One-time password: 24681357") {
		t.Fatalf("unexpected OTP mail: %+v", msg)
	}
	status, out = env.do("POST", "/api/collections/otp_api_users/auth-with-otp", "", map[string]any{
		"otpId": otpID, "password": "00000000",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("wrong OTP status = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/otp_api_users/auth-with-otp", "", map[string]any{
		"otpId": otpID, "password": "24681357",
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("auth-with-otp = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/otp_api_users/auth-with-otp", "", map[string]any{
		"otpId": otpID, "password": "24681357",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("replayed OTP status = %d %v", status, out)
	}

	// Expire a fresh OTP.
	env.advance(61 * time.Second)
	status, out = env.do("POST", "/api/collections/otp_api_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusOK {
		t.Fatalf("request-otp for expiry = %d %v", status, out)
	}
	expiredID, _ := out["otpId"].(string)
	env.advance(181 * time.Second)
	status, out = env.do("POST", "/api/collections/otp_api_users/auth-with-otp", "", map[string]any{
		"otpId": expiredID, "password": "24681357",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("expired OTP status = %d %v", status, out)
	}

	status, rec := env.do("GET", "/api/collections/otp_api_users/records/"+uid, "", nil)
	if status != http.StatusOK || rec["verified"] != true {
		t.Fatalf("verified record = %d %v", status, rec)
	}
}

func TestOTPRequestMailFailureAndRateLimitAPI(t *testing.T) {
	env := newOTPAPIEnv(t, core.AuthPolicy{MaxRequestsPerMinute: 2})
	suToken := env.loginSuperuser()
	createAuthCollectionForAPI(t, env, suToken, "otp_rate_users", true, false)
	email := "rate@example.com"
	signupAPIUser(t, env, "otp_rate_users", email, "rate-pass-1")

	env.mail.FailNext(errors.New("smtp down"))
	status, out := env.do("POST", "/api/collections/otp_rate_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusOK || out["otpId"] == "" {
		t.Fatalf("mail failure request-otp should return dummy 200: %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/otp_rate_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusOK {
		t.Fatalf("second request-otp = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/otp_rate_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusTooManyRequests {
		t.Fatalf("rate limited request-otp = %d %v", status, out)
	}
}

func TestMFAPasswordAndOTPAPI(t *testing.T) {
	env := newOTPAPIEnv(t, core.AuthPolicy{})
	suToken := env.loginSuperuser()
	createAuthCollectionForAPI(t, env, suToken, "mfa_api_users", true, false)
	email := "mfa-api@example.com"
	password := "mfa-api-pass-1"
	signupAPIUser(t, env, "mfa_api_users", email, password)
	status, col := env.do("PATCH", "/api/collections/mfa_api_users", suToken, map[string]any{
		"mfa": map[string]any{"enabled": true, "duration": 600, "rule": ""},
	})
	if status != http.StatusOK || col["mfa"].(map[string]any)["enabled"] != true {
		t.Fatalf("enable MFA = %d %v", status, col)
	}

	status, out := env.do("POST", "/api/collections/mfa_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password,
	})
	if status != http.StatusUnauthorized || out["mfaId"] == "" {
		t.Fatalf("password MFA response = %d %v", status, out)
	}
	mfaID, _ := out["mfaId"].(string)
	status, out = env.do("POST", "/api/collections/mfa_api_users/auth-with-password", "", map[string]any{
		"identity": email, "password": password, "mfaId": mfaID,
	})
	if status != http.StatusBadRequest {
		t.Fatalf("same method second factor = %d %v", status, out)
	}
	status, out = env.do("POST", "/api/collections/mfa_api_users/request-otp", "", map[string]any{"email": email})
	if status != http.StatusOK {
		t.Fatalf("request OTP for MFA = %d %v", status, out)
	}
	otpID, _ := out["otpId"].(string)
	status, out = env.do("POST", "/api/collections/mfa_api_users/auth-with-otp", "", map[string]any{
		"otpId": otpID, "password": "24681357", "mfaId": mfaID,
	})
	if status != http.StatusOK || out["token"] == "" {
		t.Fatalf("password + OTP MFA = %d %v", status, out)
	}

	env.advance(61 * time.Second)
	status, out = env.do("POST", "/api/collections/mfa_api_users/request-otp", "", map[string]any{"email": email})
	otpID2, _ := out["otpId"].(string)
	status, out = env.do("POST", "/api/collections/mfa_api_users/auth-with-otp", "", map[string]any{
		"otpId": otpID2, "password": "24681357", "mfaId": mfaID,
	})
	if status != http.StatusBadRequest || out["message"] != "Invalid or expired MFA session." {
		t.Fatalf("replayed mfaId = %d %v", status, out)
	}
}
