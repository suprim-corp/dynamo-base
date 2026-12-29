package main

import (
	"testing"
)

func TestLoadAPIConfigDefaults(t *testing.T) {
	t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "")
	t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "")
	t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "")
	t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "")
	cfg, err := loadAPIConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AllowedOrigins) != 0 || cfg.AllowCredentials || cfg.MaxBodyBytes != 4<<20 || cfg.MaxUploadBodyBytes != 64<<20 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestLoadAPIConfigParsesAndNormalizesOrigins(t *testing.T) {
	t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "https://App.Example.com/, http://localhost:5173 ,, https://App.Example.com")
	t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "true")
	t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "1024")
	t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "8388608")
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DYNAMO_BASE_CORS_ORIGINS", "")
			t.Setenv("DYNAMO_BASE_CORS_ALLOW_CREDENTIALS", "")
			t.Setenv("DYNAMO_BASE_MAX_BODY_BYTES", "")
			t.Setenv("DYNAMO_BASE_MAX_UPLOAD_BYTES", "")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			if _, err := loadAPIConfig(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
