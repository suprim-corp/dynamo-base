package core

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestTOTPKeyParsingEncryptionAndRFCVector(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, 32)
	if _, err := ParseTOTPKey(""); err == nil {
		t.Fatal("empty key must fail")
	}
	if _, err := ParseTOTPKey("short"); err == nil {
		t.Fatal("short key must fail")
	}
	parsed, err := ParseTOTPKey(base64.StdEncoding.EncodeToString(key))
	if err != nil || !bytes.Equal(parsed, key) {
		t.Fatalf("base64 key parse = %x err=%v", parsed, err)
	}
	parsed, err = ParseTOTPKey(hex.EncodeToString(key))
	if err != nil || !bytes.Equal(parsed, key) {
		t.Fatalf("hex key parse = %x err=%v", parsed, err)
	}

	secret := []byte("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	encrypted, err := encryptTOTPSecret(key, secret, "cid\x00rid")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !strings.HasPrefix(encrypted, "v1.") || strings.Contains(encrypted, string(secret)) {
		t.Fatalf("unexpected encrypted value %q", encrypted)
	}
	plain, err := decryptTOTPSecret(key, encrypted, "cid\x00rid")
	if err != nil || !bytes.Equal(plain, secret) {
		t.Fatalf("decrypt = %q err=%v", plain, err)
	}
	if _, err := decryptTOTPSecret(key, encrypted, "other\x00rid"); err == nil {
		t.Fatal("wrong AAD must fail decrypt")
	}

	code, ok := verifyTOTPSecret(string(secret), "287082", time.Unix(59, 0))
	if !ok || code != 1 {
		t.Fatalf("RFC vector verify step=%d ok=%v, want step 1", code, ok)
	}
	if _, ok := verifyTOTPSecret(string(secret), "000000", time.Unix(59, 0)); ok {
		t.Fatal("wrong code must fail")
	}
	if _, ok := verifyTOTPSecret(string(secret), "28708", time.Unix(59, 0)); ok {
		t.Fatal("short code must fail")
	}
	raw, _ := decodeTOTPSecret(string(secret))
	for _, step := range []uint64{0, 2} {
		windowCode := totpCode(raw, step)
		gotStep, ok := verifyTOTPSecret(string(secret), windowCode, time.Unix(59, 0))
		if !ok || gotStep != int64(step) {
			t.Fatalf("window step %d verify step=%d ok=%v", step, gotStep, ok)
		}
	}
	if _, ok := verifyTOTPSecret(string(secret), totpCode(raw, 3), time.Unix(59, 0)); ok {
		t.Fatal("code two steps away must fail")
	}
	if _, ok := verifyTOTPSecret("not-base32!", "287082", time.Unix(59, 0)); ok {
		t.Fatal("invalid secret must fail")
	}
	if !strings.Contains(totpProvisioningURL("Demo", "user@example.com", string(secret)), "otpauth://totp/") {
		t.Fatal("provisioning URL must use otpauth scheme")
	}
}
