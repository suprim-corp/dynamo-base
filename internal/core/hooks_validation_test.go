package core

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func hookPasswordHash(value any) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	_, err := bcrypt.Cost([]byte(s))
	return err == nil
}

func TestValidateHookRecordPreservesPasswordFieldHash(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "secret", "type": "password"}}}
	hash, err := bcrypt.GenerateFromPassword([]byte("already-hashed"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	rec := map[string]any{"id": "x", "secret": string(hash)}
	validated, err := validateHookRecordWithOriginal(col, rec, map[string]any{"id": "x", "secret": rec["secret"]})
	if err != nil {
		t.Fatal(err)
	}
	if validated["secret"] != rec["secret"] {
		t.Fatalf("password changed during hook validation: %v", validated["secret"])
	}
}

func TestValidateHookRecordHashesPlaintextPassword(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "renamed", "type": "password", "min": 8}}}
	rec := map[string]any{"id": "x", "renamed": "plaintext-password"}
	validated, err := validateHookRecordWithOriginal(col, rec, map[string]any{"id": "x", "renamed": "old-hash"})
	if err != nil {
		t.Fatal(err)
	}
	if validated["renamed"] == rec["renamed"] || !hookPasswordHash(validated["renamed"]) {
		t.Fatalf("plaintext password was not hashed: %v", validated["renamed"])
	}
}

func TestRedactRecordUsesSchemaPasswordNames(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "renamed", "type": "password"}}}
	redacted := redactRecord(col, map[string]any{"renamed": "secret"})
	if _, ok := redacted["renamed"]; ok {
		t.Fatal("renamed password leaked into hook record")
	}
}

func TestValidateHookRecordLeavesAbsentPasswordAbsent(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "secret", "type": "password"}}}
	validated, err := validateHookRecordWithOriginal(col, map[string]any{"id": "x"}, map[string]any{"id": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := validated["secret"]; ok {
		t.Fatal("absent password field was added")
	}
}

func TestRedactRecordRemovesSecretsOutsideTargetSchema(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "title", "type": "text"}}}
	redacted := redactRecord(col, map[string]any{"title": "visible", "password": "hash", "passwordHash": "hash", "tokenKey": "token", "clientSecret": "secret", "api_key": "key"})
	if redacted["title"] != "visible" {
		t.Fatal("non-secret field was redacted")
	}
	for _, key := range []string{"password", "passwordHash", "tokenKey", "clientSecret", "api_key"} {
		if _, ok := redacted[key]; ok {
			t.Fatalf("secret field %q leaked: %v", key, redacted)
		}
	}
}

func TestCloneActorUsesActorCollectionSchemaForRedaction(t *testing.T) {
	actor := &Actor{Record: map[string]any{"id": "actor", "customPassword": "hash", "name": "Ada"}, Collection: map[string]any{"fields": []any{map[string]any{"name": "customPassword", "type": "password"}}}}
	cloned := cloneActor(actor, map[string]any{"fields": []any{map[string]any{"name": "name", "type": "text"}}})
	if _, ok := cloned.Record["customPassword"]; ok {
		t.Fatal("actor password leaked when target schema differs")
	}
	if cloned.Record["name"] != "Ada" {
		t.Fatal("actor non-secret field was lost")
	}
}

func TestValidateHookRecordHashesPlaintextWithBcryptPrefix(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "secret", "type": "password", "min": 8}}}
	plain := "$2a$10$plaintext-that-is-not-a-bcrypt-hash"
	validated, err := validateHookRecordWithOriginal(col, map[string]any{"id": "x", "secret": plain}, map[string]any{"id": "x", "secret": "$2a$10$stored-hash"})
	if err != nil {
		t.Fatal(err)
	}
	if validated["secret"] == plain || !hookPasswordHash(validated["secret"]) {
		t.Fatalf("plaintext bcrypt-looking password was not hashed: %v", validated["secret"])
	}
}

func TestRedactRecordKeepsLegitimateSecretNamedSchemaFields(t *testing.T) {
	col := map[string]any{"fields": []any{
		map[string]any{"name": "tokenCount", "type": "number"},
		map[string]any{"name": "key", "type": "text"},
		map[string]any{"name": "secretQuestion", "type": "text"},
		map[string]any{"name": "credentialId", "type": "text"},
		map[string]any{"name": "tokenKey", "type": "text"},
	}}
	redacted := redactRecord(col, map[string]any{
		"tokenCount": 3, "key": "visible", "secretQuestion": "pet", "credentialId": "cred", "tokenKey": "server-secret",
	})
	for _, key := range []string{"tokenCount", "key", "secretQuestion", "credentialId"} {
		if _, ok := redacted[key]; !ok {
			t.Fatalf("known schema field %q was redacted: %v", key, redacted)
		}
	}
	if _, ok := redacted["tokenKey"]; ok {
		t.Fatal("explicit server secret tokenKey leaked")
	}
}
