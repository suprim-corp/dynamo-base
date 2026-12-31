package core

import (
	"context"
	"errors"
	"testing"

	"github.com/suprim-corp/dynamo-base/internal/testdynamo"
)

func TestAuthOTPAndMFAConfigDefaultsAndValidation(t *testing.T) {
	ctx := context.Background()
	st := testdynamo.New(t, "dynamo_base_core_auth_opts")
	app := New(st)
	app.SetTOTPKey(testTOTPKey)

	base := func(extra map[string]any) map[string]any {
		col := map[string]any{
			"name": "opts_users",
			"type": "auth",
			"fields": []any{
				map[string]any{"name": "email", "type": "email"},
			},
			"listRule": "", "viewRule": "", "createRule": "",
		}
		for k, v := range extra {
			col[k] = v
		}
		return col
	}

	col, err := app.CreateCollection(ctx, base(nil))
	if err != nil {
		t.Fatalf("default auth collection: %v", err)
	}
	otp, _ := col["otp"].(map[string]any)
	mfa, _ := col["mfa"].(map[string]any)
	if boolVal(otp, "enabled") || intVal(otp, "duration", 0) != 180 || intVal(otp, "length", 0) != 8 {
		t.Fatalf("otp defaults = %v", otp)
	}
	if boolVal(mfa, "enabled") || intVal(mfa, "duration", 0) != 600 || strVal(mfa, "rule") != "" {
		t.Fatalf("mfa defaults = %v", mfa)
	}

	var verr *ValidationError
	_, err = app.CreateCollection(ctx, base(map[string]any{
		"name": "bad_mfa_users",
		"mfa":  map[string]any{"enabled": true, "duration": 600},
		"otp":  map[string]any{"enabled": false, "duration": 180, "length": 8},
	}))
	if !errors.As(err, &verr) || verr.Fields["mfa.enabled"] == "" {
		t.Fatalf("mfa with one method err = %v", err)
	}

	_, err = app.CreateCollection(ctx, base(map[string]any{
		"name": "bad_otp_users",
		"otp":  map[string]any{"enabled": true, "duration": 5, "length": 2},
	}))
	if !errors.As(err, &verr) || verr.Fields["otp.duration"] == "" || verr.Fields["otp.length"] == "" {
		t.Fatalf("bad otp config err = %v", err)
	}

	_, err = app.CreateCollection(ctx, base(map[string]any{
		"name": "bad_mfa2_users",
		"otp":  map[string]any{"enabled": true, "duration": 180, "length": 8},
		"mfa":  map[string]any{"enabled": true, "duration": 5, "rule": "verified =="},
	}))
	if !errors.As(err, &verr) || verr.Fields["mfa.duration"] == "" || verr.Fields["mfa.rule"] == "" {
		t.Fatalf("bad mfa config err = %v", err)
	}

	updated, err := app.UpdateCollection(ctx, collectionID(col), map[string]any{
		"otp": map[string]any{"enabled": true, "duration": 300, "length": 6},
		"mfa": map[string]any{"enabled": true, "duration": 900, "rule": "verified = true"},
	})
	if err != nil {
		t.Fatalf("valid OTP/MFA update: %v", err)
	}
	methods, err := app.CollectionAuthMethods(updated)
	if err != nil {
		t.Fatalf("CollectionAuthMethods: %v", err)
	}
	if methods["otp"].(map[string]any)["enabled"] != true ||
		methods["otp"].(map[string]any)["duration"] != 300 ||
		methods["mfa"].(map[string]any)["enabled"] != true ||
		methods["mfa"].(map[string]any)["duration"] != 900 ||
		methods["totp"].(map[string]any)["enabled"] != true {
		t.Fatalf("auth methods = %v", methods)
	}
}
