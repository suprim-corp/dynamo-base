package mailer

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// FromEnv builds the configured mailer. An empty or "disabled" driver returns
// (nil, nil), meaning account emails are not configured.
func FromEnv(ctx context.Context) (Mailer, error) {
	driver := strings.ToLower(strings.TrimSpace(os.Getenv("DYNAMO_BASE_MAILER")))
	if driver == "" || driver == "disabled" {
		return nil, nil
	}
	switch driver {
	case "smtp":
		cfg, err := SMTPConfigFromEnv()
		if err != nil {
			return nil, err
		}
		return NewSMTP(cfg)
	case "ses":
		cfg, err := SESConfigFromEnv()
		if err != nil {
			return nil, err
		}
		return NewSES(ctx, cfg)
	default:
		return nil, fmt.Errorf("unknown DYNAMO_BASE_MAILER %q: must be smtp, ses or disabled", driver)
	}
}

// SMTPConfigFromEnv reads SMTP delivery configuration.
func SMTPConfigFromEnv() (SMTPConfig, error) {
	host := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SMTP_HOST"))
	from := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SMTP_FROM"))
	if host == "" {
		return SMTPConfig{}, fmt.Errorf("DYNAMO_BASE_SMTP_HOST is required when DYNAMO_BASE_MAILER=smtp")
	}
	if from == "" {
		return SMTPConfig{}, fmt.Errorf("DYNAMO_BASE_SMTP_FROM is required when DYNAMO_BASE_MAILER=smtp")
	}
	port := 587
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SMTP_PORT")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 65535 {
			return SMTPConfig{}, fmt.Errorf("invalid DYNAMO_BASE_SMTP_PORT %q: must be 1-65535", raw)
		}
		port = parsed
	}
	tlsEnabled := true
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SMTP_TLS")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return SMTPConfig{}, fmt.Errorf("invalid DYNAMO_BASE_SMTP_TLS %q: must be true or false", raw)
		}
		tlsEnabled = parsed
	}
	timeout := defaultSMTPTimeout
	if raw := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SMTP_TIMEOUT_SECONDS")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			return SMTPConfig{}, fmt.Errorf("invalid DYNAMO_BASE_SMTP_TIMEOUT_SECONDS %q: must be a positive integer", raw)
		}
		timeout = time.Duration(parsed) * time.Second
	}
	return SMTPConfig{
		Host:     host,
		Port:     port,
		Username: os.Getenv("DYNAMO_BASE_SMTP_USERNAME"),
		Password: os.Getenv("DYNAMO_BASE_SMTP_PASSWORD"),
		From:     from,
		TLS:      tlsEnabled,
		Timeout:  timeout,
	}, nil
}

// SESConfigFromEnv reads SES delivery configuration.
func SESConfigFromEnv() (SESConfig, error) {
	from := strings.TrimSpace(os.Getenv("DYNAMO_BASE_SES_FROM"))
	if from == "" {
		return SESConfig{}, fmt.Errorf("DYNAMO_BASE_SES_FROM is required when DYNAMO_BASE_MAILER=ses")
	}
	region := firstNonEmpty(os.Getenv("AWS_REGION"), os.Getenv("AWS_DEFAULT_REGION"))
	if region == "" {
		return SESConfig{}, fmt.Errorf("AWS_REGION or AWS_DEFAULT_REGION is required when DYNAMO_BASE_MAILER=ses")
	}
	accessKey := strings.TrimSpace(os.Getenv("AWS_ACCESS_KEY_ID"))
	secretKey := strings.TrimSpace(os.Getenv("AWS_SECRET_ACCESS_KEY"))
	if (accessKey == "") != (secretKey == "") {
		return SESConfig{}, fmt.Errorf("AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY must be set together when DYNAMO_BASE_MAILER=ses")
	}
	return SESConfig{
		Region:          region,
		Endpoint:        strings.TrimSpace(os.Getenv("DYNAMO_BASE_SES_ENDPOINT")),
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
		From:            from,
	}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
