package core

import (
	"fmt"
	"mime"
	"regexp"
	"strings"
)

// DefaultFileFieldMaxSize is PocketBase's default per-file limit (5 MiB).
const DefaultFileFieldMaxSize int64 = 5 << 20

var thumbSizePattern = regexp.MustCompile(`^(0|[1-9][0-9]*)x(0|[1-9][0-9]*)[tbf]?$`)

func validateFileFieldSchema(fm map[string]any, fname string) string {
	if raw, ok := fm["maxSelect"]; ok {
		n, valid := toJSONNumber(raw)
		if !valid {
			return fmt.Sprintf("Field %q: maxSelect must be a number.", fname)
		}
		v, err := n.Int64()
		if err != nil || v < 0 {
			return fmt.Sprintf("Field %q: maxSelect must be at least 0.", fname)
		}
	}
	if raw, ok := fm["maxSize"]; ok {
		n, valid := toJSONNumber(raw)
		if !valid {
			return fmt.Sprintf("Field %q: maxSize must be a number.", fname)
		}
		v, err := n.Int64()
		if err != nil || v < 0 {
			return fmt.Sprintf("Field %q: maxSize must be at least 0.", fname)
		}
	}
	if raw, ok := fm["mimeTypes"]; ok && raw != nil {
		vals, valid := stringArrayArg(raw)
		if !valid {
			return fmt.Sprintf("Field %q: mimeTypes must be an array of strings.", fname)
		}
		for _, s := range vals {
			if strings.TrimSpace(s) == "" {
				return fmt.Sprintf("Field %q: mimeTypes entries must be non-empty strings.", fname)
			}
			parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "/")
			if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
				return fmt.Sprintf("Field %q: invalid mimeType %q.", fname, s)
			}
			if parts[1] != "*" {
				if _, _, err := mime.ParseMediaType(s); err != nil {
					return fmt.Sprintf("Field %q: invalid mimeType %q.", fname, s)
				}
			}
		}
	}
	if raw, ok := fm["thumbs"]; ok && raw != nil {
		vals, valid := stringArrayArg(raw)
		if !valid {
			return fmt.Sprintf("Field %q: thumbs must be an array of strings.", fname)
		}
		for _, s := range vals {
			if !thumbSizePattern.MatchString(s) || s == "0x0" || s == "0x0t" || s == "0x0b" || s == "0x0f" {
				return fmt.Sprintf("Field %q: invalid thumb size %q.", fname, s)
			}
		}
	}
	return ""
}

// FileFieldMaxSize returns the effective per-file upload limit.
func FileFieldMaxSize(f FieldDef) int64 {
	if f.MaxSize > 0 {
		return f.MaxSize
	}
	return DefaultFileFieldMaxSize
}

// FileFieldAllowsMime reports whether an actual media type passes the field's
// mimeTypes allowlist. An empty allowlist permits every media type.
func FileFieldAllowsMime(f FieldDef, actual string) bool {
	if len(f.MimeTypes) == 0 {
		return true
	}
	actual = strings.ToLower(strings.TrimSpace(actual))
	slash := strings.IndexByte(actual, '/')
	actualMajor := actual
	if slash >= 0 {
		actualMajor = actual[:slash]
	}
	for _, allowed := range f.MimeTypes {
		allowed = strings.ToLower(strings.TrimSpace(allowed))
		if allowed == actual || allowed == "*/*" {
			return true
		}
		if strings.HasSuffix(allowed, "/*") && strings.TrimSuffix(allowed, "/*") == actualMajor {
			return true
		}
	}
	return false
}

func fileValues(rec map[string]any, fieldName string) []string {
	raw, ok := rec[fieldName]
	if !ok || raw == nil {
		return nil
	}
	return stringValues(raw)
}

func stringValues(raw any) []string {
	switch x := raw.(type) {
	case string:
		if x == "" {
			return nil
		}
		return []string{x}
	case []string:
		out := make([]string, 0, len(x))
		for _, s := range x {
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(x))
		for _, el := range x {
			if s, ok := el.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func fileMaxSelect(f FieldDef) int {
	if f.MaxSelect <= 1 {
		return 1
	}
	return f.MaxSelect
}

func isSafeStoredFilename(name string) bool {
	if name == "" || len(name) > 255 || name == "." || name == ".." {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00\r\n") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func stringArrayArg(raw any) ([]string, bool) {
	vals, ok := raw.([]any)
	if !ok {
		if list, ok := raw.([]string); ok {
			return append([]string(nil), list...), true
		}
		return nil, false
	}
	out := make([]string, 0, len(vals))
	for _, el := range vals {
		s, ok := el.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}
