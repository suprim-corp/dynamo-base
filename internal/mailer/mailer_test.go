package mailer

import (
	"context"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoryMailerRecordsAndFailsOnce(t *testing.T) {
	m := NewMemory()
	msg := Message{To: []string{"user@example.com"}, Subject: "Hello", TextBody: "Body"}
	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	m.FailNext(os.ErrPermission)
	if err := m.Send(context.Background(), msg); err == nil {
		t.Fatal("expected one-shot failure")
	}
	if len(m.Messages()) != 1 {
		t.Fatalf("messages = %d, want 1", len(m.Messages()))
	}
	got := m.Messages()[0]
	got.To[0] = "mutated@example.com"
	if m.Messages()[0].To[0] != "user@example.com" {
		t.Fatal("Messages must return a copy")
	}
	m.Reset()
	if len(m.Messages()) != 0 {
		t.Fatal("Reset should clear messages")
	}
}

func TestDefaultTemplatesRenderContext(t *testing.T) {
	tpl := DefaultTemplates()
	data := TemplateData{
		App:        AppInfo{Name: "Demo App", URL: "https://demo.example"},
		Collection: CollectionInfo{ID: "c1", Name: "users", Type: "auth"},
		Record:     map[string]any{"email": "user@example.com"},
		Email:      "user@example.com",
		NewEmail:   "new@example.com",
		Token:      "token-value",
		ActionURL:  "https://demo.example/verify-email?token=token-value",
		ExpiresAt:  "2030-01-01T00:00:00Z",
	}
	subject, body, err := tpl.Render(KindVerification, data)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !strings.Contains(subject, "Demo App") || !strings.Contains(body, "users") || !strings.Contains(body, "token-value") {
		t.Fatalf("unexpected rendered mail: subject=%q body=%q", subject, body)
	}
}

func TestLoadTemplatesOverridesSelectedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "password_reset.subject.txt"), []byte("Reset {{.App.Name}}"), 0o600); err != nil {
		t.Fatalf("write override: %v", err)
	}
	tpl, err := LoadTemplates(dir)
	if err != nil {
		t.Fatalf("LoadTemplates: %v", err)
	}
	subject, _, err := tpl.Render(KindPasswordReset, TemplateData{App: AppInfo{Name: "Demo"}})
	if err != nil || subject != "Reset Demo" {
		t.Fatalf("override subject = %q err=%v", subject, err)
	}
	subject, _, err = tpl.Render(KindVerification, TemplateData{
		App: AppInfo{Name: "Demo"}, Collection: CollectionInfo{Name: "users"},
		Record: map[string]any{"email": "u@example.com"}, Email: "u@example.com", Token: "t",
	})
	if err != nil || !strings.Contains(subject, "Demo") {
		t.Fatalf("default verification subject = %q err=%v", subject, err)
	}
	if _, err := LoadTemplates(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("expected missing template directory error")
	}
	if err := os.WriteFile(filepath.Join(dir, "verification.text.txt"), []byte("{{.Missing.Key}}"), 0o600); err != nil {
		t.Fatalf("write malformed override: %v", err)
	}
	tpl, err = LoadTemplates(dir)
	if err != nil {
		t.Fatalf("parse template with missing key: %v", err)
	}
	if _, _, err := tpl.Render(KindVerification, TemplateData{}); err == nil {
		t.Fatal("expected missing template key error at render")
	}
}

func TestSMTPBuildMessageAndValidation(t *testing.T) {
	from := mail.Address{Name: "Demo", Address: "from@example.com"}
	raw, recipients, err := buildMessage(from, Message{
		To:       []string{"User <user@example.com>"},
		Subject:  "Hello",
		TextBody: "Line 1\nLine 2",
	})
	if err != nil {
		t.Fatalf("buildMessage: %v", err)
	}
	if len(recipients) != 1 || recipients[0] != "user@example.com" {
		t.Fatalf("recipients = %v", recipients)
	}
	msg := string(raw)
	if !strings.Contains(msg, "From: \"Demo\" <from@example.com>\r\n") ||
		!strings.Contains(msg, "To: \"User\" <user@example.com>\r\n") ||
		!strings.Contains(msg, "Subject: ") ||
		!strings.Contains(msg, "Line 1\r\nLine 2\r\n") {
		t.Fatalf("unexpected SMTP message:\n%s", msg)
	}
	if _, _, err := buildMessage(from, Message{To: []string{"user@example.com"}, Subject: "bad\nsubject"}); err == nil {
		t.Fatal("expected subject newline error")
	}
	if _, _, err := buildMessage(from, Message{To: []string{"not-an-address"}}); err == nil {
		t.Fatal("expected invalid recipient error")
	}
	if _, err := NewSMTP(SMTPConfig{}); err == nil {
		t.Fatal("expected missing host error")
	}
	if _, err := NewSMTP(SMTPConfig{Host: "localhost", Port: 70000, From: "from@example.com"}); err == nil {
		t.Fatal("expected invalid port error")
	}
}

func TestSESConfigValidation(t *testing.T) {
	for _, key := range []string{"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"} {
		t.Setenv(key, "")
	}
	t.Setenv("DYNAMO_BASE_SES_FROM", "noreply@example.com")
	if _, err := SESConfigFromEnv(); err == nil {
		t.Fatal("expected missing SES region error")
	}
	t.Setenv("AWS_REGION", "us-east-1")
	if _, err := NewSES(context.Background(), SESConfig{Region: "us-east-1", From: "bad"}); err == nil {
		t.Fatal("expected invalid SES From error")
	}
	if _, err := NewSES(context.Background(), SESConfig{Region: "us-east-1", From: "noreply@example.com", AccessKeyID: "only-key"}); err == nil {
		t.Fatal("expected incomplete SES credentials error")
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "key-only")
	if _, err := SESConfigFromEnv(); err == nil {
		t.Fatal("expected paired env credentials error")
	}
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	cfg, err := SESConfigFromEnv()
	if err != nil || cfg.Region != "us-east-1" || cfg.From != "noreply@example.com" {
		t.Fatalf("SESConfigFromEnv = %+v err=%v", cfg, err)
	}
}

func TestMailerConfigFromEnv(t *testing.T) {
	t.Setenv("DYNAMO_BASE_MAILER", "")
	if m, err := FromEnv(context.Background()); err != nil || m != nil {
		t.Fatalf("disabled FromEnv = %v, %v", m, err)
	}
	t.Setenv("DYNAMO_BASE_MAILER", "smtp")
	t.Setenv("DYNAMO_BASE_SMTP_HOST", "smtp.example.com")
	t.Setenv("DYNAMO_BASE_SMTP_FROM", "noreply@example.com")
	t.Setenv("DYNAMO_BASE_SMTP_PORT", "2525")
	t.Setenv("DYNAMO_BASE_SMTP_TLS", "false")
	cfg, err := SMTPConfigFromEnv()
	if err != nil {
		t.Fatalf("SMTPConfigFromEnv: %v", err)
	}
	if cfg.Port != 2525 || cfg.TLS {
		t.Fatalf("smtp config = %+v", cfg)
	}
	if _, err := NewSMTP(cfg); err != nil {
		t.Fatalf("NewSMTP: %v", err)
	}
	t.Setenv("DYNAMO_BASE_MAILER", "ses")
	t.Setenv("DYNAMO_BASE_SES_FROM", "")
	if _, err := FromEnv(context.Background()); err == nil {
		t.Fatal("expected missing SES from error")
	}
	t.Setenv("DYNAMO_BASE_MAILER", "bogus")
	if _, err := FromEnv(context.Background()); err == nil {
		t.Fatal("expected unknown driver error")
	}
	t.Setenv("DYNAMO_BASE_MAILER", "smtp")
	t.Setenv("DYNAMO_BASE_SMTP_PORT", "bad")
	if _, err := SMTPConfigFromEnv(); err == nil {
		t.Fatal("expected invalid port error")
	}
}
