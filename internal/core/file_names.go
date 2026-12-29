package core

import (
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"
)

func splitFileKey(key string) (base, modifier string) {
	if strings.HasPrefix(key, "+") && len(key) > 1 {
		return key[1:], "prepend"
	}
	if strings.HasSuffix(key, "+") && len(key) > 1 {
		return key[:len(key)-1], "append"
	}
	if strings.HasSuffix(key, "-") && len(key) > 1 {
		return key[:len(key)-1], "subtract"
	}
	return key, ""
}

func sanitizeOriginalFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = path.Base(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
		default:
			b.WriteByte('_')
		}
	}
	s := b.String()
	for strings.Contains(s, "..") {
		s = strings.ReplaceAll(s, "..", "_")
	}
	s = strings.TrimLeft(s, ".")
	s = strings.Trim(s, " _")
	if s == "" {
		s = "file"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	return s
}

func storedFilename(original string, used map[string]bool) string {
	for {
		safe := sanitizeOriginalFilename(original)
		name := genID() + "_" + safe
		if len(name) > 120 {
			name = genID() + "_file"
		}
		if !used[name] {
			used[name] = true
			return name
		}
	}
}

func detectContentType(data []byte) string {
	ct := http.DetectContentType(data)
	if mt, _, err := mime.ParseMediaType(ct); err == nil {
		return strings.ToLower(mt)
	}
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

func validateUpload(f FieldDef, upload FileUpload) (string, string) {
	max := FileFieldMaxSize(f)
	if int64(len(upload.Data)) > max {
		return "", fmt.Sprintf("Failed to upload %q - the maximum allowed file size is %d bytes.",
			sanitizeOriginalFilename(upload.Filename), max)
	}
	contentType := detectContentType(upload.Data)
	if !FileFieldAllowsMime(f, contentType) {
		return "", fmt.Sprintf("Failed to upload %q due to unsupported file type.",
			sanitizeOriginalFilename(upload.Filename))
	}
	return contentType, ""
}

func parseFileNames(raw any) ([]string, bool) {
	if raw == nil {
		return nil, true
	}
	switch x := raw.(type) {
	case string:
		if x == "" {
			return nil, true
		}
		return []string{x}, true
	case []string:
		return append([]string(nil), x...), true
	case []any:
		out := make([]string, 0, len(x))
		for _, el := range x {
			s, ok := el.(string)
			if !ok {
				return nil, false
			}
			if s != "" {
				out = append(out, s)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func fileNameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

func appendUniqueStrings(dst []string, names ...string) []string {
	seen := fileNameSet(dst)
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		dst = append(dst, n)
	}
	return dst
}

func subtractNames(base, remove []string) []string {
	drop := fileNameSet(remove)
	out := make([]string, 0, len(base))
	for _, n := range base {
		if !drop[n] {
			out = append(out, n)
		}
	}
	return out
}
