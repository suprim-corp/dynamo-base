package core

import "testing"

func TestValidateHookRecordPreservesPasswordFieldHash(t *testing.T) {
	col := map[string]any{"fields": []any{map[string]any{"name": "password", "type": "password"}}}
	rec := map[string]any{"id": "x", "password": "$2a$10$already-hashed"}
	validated, err := validateHookRecord(col, rec)
	if err != nil {
		t.Fatal(err)
	}
	if validated["password"] != rec["password"] {
		t.Fatalf("password changed during hook validation: %v", validated["password"])
	}
}
