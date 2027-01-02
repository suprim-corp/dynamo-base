package main

import (
	"context"
	"testing"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/blobstore"
)

func TestLoadBlobStoreDisabledWithoutBucket(t *testing.T) {
	t.Setenv("DYNAMO_BASE_FILES_BUCKET", "")
	blobs, err := loadBlobStore(context.Background())
	if err != nil || blobs != nil {
		t.Fatalf("loadBlobStore without bucket = %T, %v; want nil", blobs, err)
	}
}

func TestLoadBlobStoreUsesServeS3Environment(t *testing.T) {
	t.Setenv("DYNAMO_BASE_FILES_BUCKET", "migration-files")
	t.Setenv("DYNAMO_BASE_FILES_ENDPOINT", "http://127.0.0.1:9000")
	t.Setenv("AWS_REGION", "eu-west-1")
	t.Setenv("AWS_ACCESS_KEY_ID", "test-key")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test-secret")
	blobs, err := loadBlobStore(context.Background())
	if err != nil {
		t.Fatalf("loadBlobStore: %v", err)
	}
	if _, ok := blobs.(*blobstore.S3); !ok {
		t.Fatalf("loadBlobStore type = %T, want *blobstore.S3", blobs)
	}
}

func TestLoadAPIConfigDefaults(t *testing.T) {
	t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "")
	t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "")
	t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "")
	t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "")
	t.Setenv("DYNAMO_BASE_TRUSTED_PROXIES", "")
	cfg, err := loadAPIConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AllowedOrigins) != 0 || len(cfg.TrustedProxies) != 0 || cfg.AllowCredentials || cfg.MaxBodyBytes != 4<<20 || cfg.MaxUploadBodyBytes != 64<<20 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadAPIConfigParsesAndNormalizesOrigins(t *testing.T) {
	t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "https://App.Example.com/, http://localhost:5173 ,, https://App.Example.com")
	t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "true")
	t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "1024")
	t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "8388608")
	t.Setenv("DYNAMO_BASE_TRUSTED_PROXIES", "10.0.0.1/8, 192.0.2.5")
	cfg, err := loadAPIConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.AllowCredentials || cfg.MaxBodyBytes != 1024 || cfg.MaxUploadBodyBytes != 8388608 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "https://app.example.com" || cfg.AllowedOrigins[1] != "http://localhost:5173" {
		t.Fatalf("origins = %v", cfg.AllowedOrigins)
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0] != "10.0.0.0/8" || cfg.TrustedProxies[1] != "192.0.2.5" {
		t.Fatalf("trusted proxies = %v", cfg.TrustedProxies)
	}
}

func TestLoadAuthPolicyParsesAndRejectsInvalid(t *testing.T) {
	for k := range map[string]string{
		"DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS":      "",
		"DYNAMO_BASE_AUTH_COOLDOWN_SECONDS":       "",
		"DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE":  "",
		"DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS": "",
	} {
		t.Setenv(k, "")
	}
	policy, err := loadAuthPolicy()
	if err != nil || policy.TokenTTL != 0 || policy.RequestCooldown != 0 || policy.MaxRequestsPerMinute != 0 {
		t.Fatalf("default policy = %+v err=%v", policy, err)
	}
	t.Setenv("DYNAMO_BASE_AUTH_TOKEN_TTL_SECONDS", "3600")
	t.Setenv("DYNAMO_BASE_AUTH_COOLDOWN_SECONDS", "30")
	t.Setenv("DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE", "5")
	t.Setenv("DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS", "7")
	policy, err = loadAuthPolicy()
	if err != nil {
		t.Fatalf("loadAuthPolicy: %v", err)
	}
	if policy.TokenTTL != time.Hour || policy.RequestCooldown != 30*time.Second ||
		policy.MaxRequestsPerMinute != 5 || policy.MaxChallengeAttempts != 7 {
		t.Fatalf("policy = %+v", policy)
	}
	t.Setenv("DYNAMO_BASE_AUTH_MAX_CHALLENGE_ATTEMPTS", "0")
	if _, err := loadAuthPolicy(); err == nil {
		t.Fatal("expected invalid challenge attempts error")
	}
	t.Setenv("DYNAMO_BASE_AUTH_RATE_LIMIT_PER_MINUTE", "0")
	if _, err := loadAuthPolicy(); err == nil {
		t.Fatal("expected invalid rate limit error")
	}
}

func TestLoadHooksConfig(t *testing.T) {
	t.Setenv("DYNAMO_BASE_JS_HOOKS_DIR", "  /tmp/hooks  ")
	t.Setenv("DYNAMO_BASE_JS_HOOKS_TIMEOUT", "2500")
	t.Setenv("DYNAMO_BASE_JS_HOOKS_MAX_STACK", "2048")
	cfg, err := loadHooksConfig()
	if err != nil || cfg.Dir != "/tmp/hooks" || cfg.Timeout != 2500*time.Millisecond || cfg.MaxStack != 2048 {
		t.Fatalf("configured hooks = %#v %v", cfg, err)
	}
	t.Setenv("DYNAMO_BASE_JS_HOOKS_DIR", "")
	t.Setenv("DYNAMO_BASE_JS_HOOKS_TIMEOUT", "")
	t.Setenv("DYNAMO_BASE_JS_HOOKS_MAX_STACK", "")
	cfg, err = loadHooksConfig()
	if err != nil || cfg.Dir != "" || cfg.Timeout != time.Second || cfg.MaxStack <= 0 {
		t.Fatalf("default hooks = %#v %v", cfg, err)
	}
	for _, raw := range []string{"0", "30001", "bad"} {
		t.Setenv("DYNAMO_BASE_JS_HOOKS_TIMEOUT", raw)
		if _, err := loadHooksConfig(); err == nil {
			t.Fatalf("timeout %q should fail", raw)
		}
	}
}

func TestLoadTOTPKey(t *testing.T) {
	t.Setenv("DYNAMO_BASE_AUTH_PEPPER", "")
	pepper, err := loadAuthPepper()
	if err != nil || pepper != nil {
		t.Fatalf("empty pepper = %v err=%v", pepper, err)
	}
	t.Setenv("DYNAMO_BASE_AUTH_PEPPER", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	pepper, err = loadAuthPepper()
	if err != nil || len(pepper) != 32 {
		t.Fatalf("hex pepper len=%d err=%v", len(pepper), err)
	}
	t.Setenv("DYNAMO_BASE_AUTH_PEPPER", "bad")
	if _, err := loadAuthPepper(); err == nil {
		t.Fatal("expected invalid pepper error")
	}
	t.Setenv("DYNAMO_BASE_TOTP_KEY", "")
	key, err := loadTOTPKey()
	if err != nil || key != nil {
		t.Fatalf("empty TOTP key = %v err=%v", key, err)
	}
	t.Setenv("DYNAMO_BASE_TOTP_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	key, err = loadTOTPKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("hex TOTP key len=%d err=%v", len(key), err)
	}
	t.Setenv("DYNAMO_BASE_TOTP_KEY", "not-a-valid-key")
	if _, err := loadTOTPKey(); err == nil {
		t.Fatal("expected invalid TOTP key error")
	}
}

func TestLoadLogDefaults(t *testing.T) {
	t.Setenv("DYNAMO_BASE_LOGS_ENABLED", "")
	t.Setenv("DYNAMO_BASE_LOG_RETENTION_DAYS", "")
	enabled, retention, err := loadLogDefaults()
	if err != nil || !enabled || retention != 30 {
		t.Fatalf("default logs = %v %d %v", enabled, retention, err)
	}
	t.Setenv("DYNAMO_BASE_LOGS_ENABLED", "false")
	t.Setenv("DYNAMO_BASE_LOG_RETENTION_DAYS", "7")
	enabled, retention, err = loadLogDefaults()
	if err != nil || enabled || retention != 7 {
		t.Fatalf("configured logs = %v %d %v", enabled, retention, err)
	}
	t.Setenv("DYNAMO_BASE_LOGS_ENABLED", "maybe")
	if _, _, err := loadLogDefaults(); err == nil {
		t.Fatal("expected invalid enabled error")
	}
	t.Setenv("DYNAMO_BASE_LOGS_ENABLED", "true")
	t.Setenv("DYNAMO_BASE_LOG_RETENTION_DAYS", "0")
	if _, _, err := loadLogDefaults(); err == nil {
		t.Fatal("expected invalid retention error")
	}
}

func TestLoadAPIConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "invalid credentials", env: map[string]string{"DYNAMO_BASE_CORS_ALLOW_CREDENTIALS": "maybe"}},
		{name: "zero body", env: map[string]string{"DYNAMO_BASE_MAX_BODY_BYTES": "0"}},
		{name: "invalid body", env: map[string]string{"DYNAMO_BASE_MAX_BODY_BYTES": "abc"}},
		{name: "zero upload body", env: map[string]string{"DYNAMO_BASE_MAX_UPLOAD_BYTES": "0"}},
		{name: "invalid upload body", env: map[string]string{"DYNAMO_BASE_MAX_UPLOAD_BYTES": "abc"}},
		{name: "wildcard with credentials", env: map[string]string{
			"DYNAMO_BASE_CORS_ORIGINS":           "*",
			"DYNAMO_BASE_CORS_ALLOW_CREDENTIALS": "true",
		}},
		{name: "invalid origin", env: map[string]string{"DYNAMO_BASE_CORS_ORIGINS": "not-an-origin"}},
		{name: "invalid trusted proxy", env: map[string]string{"DYNAMO_BASE_TRUSTED_PROXIES": "not-an-ip"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "")
			t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "")
			t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "")
			t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "")
			t.Setenv("DYNAMO_BASE_TRUSTED_PROXIES", "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if _, err := loadAPIConfig(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
