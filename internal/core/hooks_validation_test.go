package core

import "testing"

func TestValidateHookRecordPreservesPasswordFieldHash(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "secret", "type": "password"}}}
	rec := map[string]any{"id": "x", "secret": "$2a$10$already-hashed"}
	validated, err := validateHookRecord(col, rec)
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
	validated, err := validateHookRecord(col, rec)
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
	validated, err := validateHookRecord(col, map[string]any{"id": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := validated["secret"]; ok {
		t.Fatal("absent password field was added")
	}
}
