package mailer

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

// Kind identifies an account auth email template.
type Kind string

const (
	KindVerification  Kind = "verification"
	KindPasswordReset Kind = "password_reset"
	KindEmailChange   Kind = "email_change"
	KindOTP           Kind = "otp"
)

// AppInfo is the application context exposed to templates.
type AppInfo struct {
	Name string
	URL  string
}

// CollectionInfo is the collection context exposed to templates.
type CollectionInfo struct {
	ID   string
	Name string
	Type string
}

// TemplateData is the safe data passed to email templates.
type TemplateData struct {
	App        AppInfo
	Collection CollectionInfo
	Record     map[string]any
	Email      string
	NewEmail   string
	Token      string
	ActionURL  string
	ExpiresAt  string
	OTP        string
	OTPID      string
}

// Templates holds parsed subject and body templates for all auth email kinds.
type Templates struct {
	templates map[Kind]renderedTemplate
}

type renderedTemplate struct {
	subject *template.Template
	text    *template.Template
}

//go:embed templates/*.txt
var templateFiles embed.FS

var templateKinds = []Kind{KindVerification, KindPasswordReset, KindEmailChange, KindOTP}

// DefaultTemplates returns the embedded templates.
func DefaultTemplates() *Templates {
	t, err := parseTemplates(nil)
	if err != nil {
		panic("mailer: invalid embedded templates: " + err.Error())
	}
	return t
}

// LoadTemplates returns embedded templates optionally overridden by files in
// dir. A missing override file keeps the embedded template.
func LoadTemplates(dir string) (*Templates, error) {
	if dir == "" {
		return DefaultTemplates(), nil
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("mail template directory %q: %w", dir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("mail template path %q is not a directory", dir)
	}
	overrides := map[string]*string{}
	for _, kind := range templateKinds {
		for _, suffix := range []string{"subject", "text"} {
			name := string(kind) + "." + suffix + ".txt"
			data, err := os.ReadFile(filepath.Join(dir, name))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read mail template %q: %w", name, err)
			}
			text := string(data)
			overrides[name] = &text
		}
	}
	return parseTemplates(overrides)
}

func parseTemplates(overrides map[string]*string) (*Templates, error) {
	out := &Templates{templates: make(map[Kind]renderedTemplate, len(templateKinds))}
	for _, kind := range templateKinds {
		subjectName := string(kind) + ".subject.txt"
		textName := string(kind) + ".text.txt"
		subjectSrc, err := templateSource(subjectName, overrides)
		if err != nil {
			return nil, err
		}
		textSrc, err := templateSource(textName, overrides)
		if err != nil {
			return nil, err
		}
		subject, err := template.New(subjectName).Option("missingkey=error").Parse(subjectSrc)
		if err != nil {
			return nil, fmt.Errorf("parse mail template %q: %w", subjectName, err)
		}
		text, err := template.New(textName).Option("missingkey=error").Parse(textSrc)
		if err != nil {
			return nil, fmt.Errorf("parse mail template %q: %w", textName, err)
		}
		out.templates[kind] = renderedTemplate{subject: subject, text: text}
	}
	return out, nil
}

func templateSource(name string, overrides map[string]*string) (string, error) {
	if overrides != nil {
		if src, ok := overrides[name]; ok {
			return *src, nil
		}
	}
	data, err := templateFiles.ReadFile("templates/" + name)
	if err != nil {
		return "", fmt.Errorf("read embedded mail template %q: %w", name, err)
	}
	return string(data), nil
}

// Render renders the subject and text body for kind using data.
func (t *Templates) Render(kind Kind, data TemplateData) (subject, body string, err error) {
	if t == nil {
		return "", "", errors.New("mailer: templates are not configured")
	}
	rt, ok := t.templates[kind]
	if !ok {
		return "", "", fmt.Errorf("mailer: unknown template kind %q", kind)
	}
	var sb, bb strings.Builder
	if err := rt.subject.Execute(&sb, data); err != nil {
		return "", "", fmt.Errorf("render %s subject: %w", kind, err)
	}
	if err := rt.text.Execute(&bb, data); err != nil {
		return "", "", fmt.Errorf("render %s body: %w", kind, err)
	}
	return sb.String(), bb.String(), nil
}
