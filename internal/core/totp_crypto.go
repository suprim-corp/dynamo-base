package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpDigits   = 6
	totpPeriod   = 30
	totpWindow   = 1
	totpKeyBytes = 32
)

var errInvalidTOTPSecret = errors.New("invalid TOTP secret")

// ParseTOTPKey parses a 32-byte TOTP encryption key from base64 or hex.
func ParseTOTPKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("empty TOTP key")
	}
	decoders := []func(string) ([]byte, error){
		base64.StdEncoding.DecodeString,
		base64.RawStdEncoding.DecodeString,
		base64.URLEncoding.DecodeString,
		base64.RawURLEncoding.DecodeString,
		hex.DecodeString,
	}
	for _, decode := range decoders {
		key, err := decode(raw)
		if err == nil && len(key) == totpKeyBytes {
			return key, nil
		}
	}
	return nil, errors.New("TOTP key must decode to 32 bytes (base64 or hex)")
}

func encodeTOTPSecret(raw []byte) string {
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
}

func decodeTOTPSecret(encoded string) ([]byte, error) {
	encoded = strings.ToUpper(strings.TrimSpace(encoded))
	if encoded == "" {
		return nil, errInvalidTOTPSecret
	}
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return nil, errInvalidTOTPSecret
	}
	return raw, nil
}

func generateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return encodeTOTPSecret(raw), nil
}

func encryptTOTPSecret(key, secret []byte, aad string) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nil, nonce, secret, []byte(aad))
	payload := append(nonce, sealed...)
	return "v1." + base64.RawURLEncoding.EncodeToString(payload), nil
}

func decryptTOTPSecret(key []byte, value, aad string) ([]byte, error) {
	raw, ok := strings.CutPrefix(value, "v1.")
	if !ok {
		return nil, errInvalidTOTPSecret
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, errInvalidTOTPSecret
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(payload) < gcm.NonceSize() {
		return nil, errInvalidTOTPSecret
	}
	nonce, ciphertext := payload[:gcm.NonceSize()], payload[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return nil, errInvalidTOTPSecret
	}
	return plain, nil
}

func totpProvisioningURL(issuer, account, secret string) string {
	if issuer == "" {
		issuer = defaultAppName
	}
	if account == "" {
		account = "account"
	}
	values := url.Values{}
	values.Set("secret", secret)
	values.Set("issuer", issuer)
	values.Set("algorithm", "SHA1")
	values.Set("digits", "6")
	values.Set("period", "30")
	label := url.PathEscape(issuer + ":" + account)
	return "otpauth://totp/" + label + "?" + values.Encode()
}

func totpCode(secret []byte, step uint64) string {
	mac := hmac.New(sha1.New, secret)
	var counter [8]byte
	binary.BigEndian.PutUint64(counter[:], step)
	_, _ = mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := int(sum[offset]&0x7f)<<24 |
		int(sum[offset+1]&0xff)<<16 |
		int(sum[offset+2]&0xff)<<8 |
		int(sum[offset+3]&0xff)
	return fmt.Sprintf("%06d", value%1000000)
}

func validTOTPCodeFormat(code string) bool {
	if len(code) != totpDigits {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

func verifyTOTPSecret(secret string, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if !validTOTPCodeFormat(code) {
		return 0, false
	}
	key, err := decodeTOTPSecret(secret)
	if err != nil {
		return 0, false
	}
	step := now.Unix() / totpPeriod
	for offset := -totpWindow; offset <= totpWindow; offset++ {
		candidate := step + int64(offset)
		if candidate < 0 {
			continue
		}
		expected := totpCode(key, uint64(candidate))
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return candidate, true
		}
	}
	return 0, false
}
