package mailer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

const defaultSMTPTimeout = 15 * time.Second

// SMTPConfig configures delivery through an SMTP server.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	// TLS enables STARTTLS (or implicit TLS on port 465). Disable only for
	// local unencrypted test servers.
	TLS     bool
	Timeout time.Duration
}

// SMTP sends messages through an SMTP server.
type SMTP struct {
	cfg  SMTPConfig
	from *mail.Address
}

// NewSMTP validates cfg and creates an SMTP mailer.
func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, errors.New("smtp host is required")
	}
	if cfg.Port == 0 {
		cfg.Port = 587
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("smtp port %d is invalid", cfg.Port)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultSMTPTimeout
	}
	from, err := mail.ParseAddress(strings.TrimSpace(cfg.From))
	if err != nil || strings.TrimSpace(cfg.From) == "" {
		return nil, errors.New("smtp from address is invalid")
	}
	return &SMTP{cfg: cfg, from: from}, nil
}

// Send delivers msg through the configured SMTP server.
func (s *SMTP) Send(ctx context.Context, msg Message) error {
	raw, recipients, err := buildMessage(*s.from, msg)
	if err != nil {
		return err
	}
	host := strings.TrimSpace(s.cfg.Host)
	addr := net.JoinHostPort(host, strconv.Itoa(s.cfg.Port))
	deadline := time.Now().Add(s.cfg.Timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dialer := &net.Dialer{Timeout: s.cfg.Timeout}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: host}
	directTLS := s.cfg.TLS && s.cfg.Port == 465

	var conn net.Conn
	if directTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial %s: %w", addr, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("smtp set deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("smtp handshake: %w", err)
	}
	defer client.Close()

	if s.cfg.TLS && !directTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return errors.New("smtp server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}
	if s.cfg.Username != "" {
		auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(s.from.Address); err != nil {
		return fmt.Errorf("smtp mail from: %w", err)
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp rcpt to: %w", err)
		}
	}
	writer, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := writer.Write(raw); err != nil {
		_ = writer.Close()
		return fmt.Errorf("smtp write body: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("smtp finish body: %w", err)
	}
	_ = client.Quit()
	return nil
}

func buildMessage(from mail.Address, msg Message) ([]byte, []string, error) {
	if len(msg.To) == 0 {
		return nil, nil, errors.New("smtp message has no recipients")
	}
	if strings.ContainsAny(msg.Subject, "\r\n") {
		return nil, nil, errors.New("smtp subject must not contain newlines")
	}
	recipients := make([]string, 0, len(msg.To))
	toHeaders := make([]string, 0, len(msg.To))
	for _, raw := range msg.To {
		addr, err := mail.ParseAddress(strings.TrimSpace(raw))
		if err != nil || strings.TrimSpace(raw) == "" {
			return nil, nil, errors.New("smtp recipient address is invalid")
		}
		recipients = append(recipients, addr.Address)
		toHeaders = append(toHeaders, addr.String())
	}
	var b strings.Builder
	b.WriteString("From: " + from.String() + "\r\n")
	b.WriteString("To: " + strings.Join(toHeaders, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", msg.Subject) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	body := strings.ReplaceAll(msg.TextBody, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\r\n") {
		b.WriteString("\r\n")
	}
	return []byte(b.String()), recipients, nil
}
