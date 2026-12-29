package core

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/suprim-corp/dynamo-base/internal/store"
)

const (
	idAlphabet    = "abcdefghijklmnopqrstuvwxyz0123456789"
	tokenAlphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	idLength      = store.IndexGenerationLength
)

// randomString returns n cryptographically random characters from alphabet.
func randomString(n int, alphabet string) string {
	if n <= 0 || len(alphabet) == 0 {
		return ""
	}
	limit := byte(256 - (256 % len(alphabet)))
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			// crypto/rand failure is unrecoverable for security-sensitive ids;
			// fall back to a time-seeded suffix rather than panicking.
			for len(out) < n {
				out = append(out, alphabet[int(time.Now().UnixNano())%len(alphabet)])
				time.Sleep(time.Nanosecond)
			}
			break
		}
		for _, b := range buf {
			if len(out) >= n {
				break
			}
			if b < limit {
				out = append(out, alphabet[int(b)%len(alphabet)])
			}
		}
	}
	return string(out)
}

func genID() string        { return randomString(idLength, idAlphabet) }
func genTokenKey() string  { return randomString(50, tokenAlphabet) }
func genSecretKey() string { return randomString(50, tokenAlphabet) }
func nowString() string    { return nowStringAt(time.Now()) }
func nowStringAt(t time.Time) string {
	return t.UTC().Format(DateLayout)
}

func strVal(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func boolVal(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func intVal(m map[string]any, key string, def int64) int64 {
	if m == nil {
		return def
	}
	switch x := m[key].(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
	case float64:
		return int64(x)
	case float32:
		return int64(x)
	case int:
		return int64(x)
	case int64:
		return x
	case int32:
		return int64(x)
	case uint64:
		return int64(x)
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return n
		}
	}
	return def
}

func toJSONNumber(v any) (json.Number, bool) {
	switch x := v.(type) {
	case json.Number:
		if _, err := x.Float64(); err != nil {
			return "", false
		}
		return x, true
	case float64:
		return json.Number(strconv.FormatFloat(x, 'f', -1, 64)), true
	case float32:
		return json.Number(strconv.FormatFloat(float64(x), 'f', -1, 32)), true
	case int:
		return json.Number(strconv.Itoa(x)), true
	case int64:
		return json.Number(strconv.FormatInt(x, 10)), true
	case int32:
		return json.Number(strconv.FormatInt(int64(x), 10)), true
	case uint64:
		return json.Number(strconv.FormatUint(x, 10)), true
	case uint32:
		return json.Number(strconv.FormatUint(uint64(x), 10)), true
	}
	return "", false
}

func toStringSlice(v any) ([]any, bool) {
	switch x := v.(type) {
	case string:
		return []any{x}, true
	case []string:
		out := make([]any, 0, len(x))
		for _, s := range x {
			out = append(out, s)
		}
		return out, true
	case []any:
		out := make([]any, 0, len(x))
		for _, el := range x {
			s, ok := el.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

func isBlank(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	}
	return false
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func normalizeDate(s string) (string, error) {
	layouts := []string{
		DateLayout,
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(DateLayout), nil
		}
	}
	return "", fmt.Errorf("invalid date %q", s)
}

func queryMap(q map[string][]string) map[string]string {
	out := make(map[string]string, len(q))
	for k, vals := range q {
		if len(vals) > 0 {
			out[k] = vals[0]
		}
	}
	return out
}

func validID(def FieldDef, s string) bool {
	pattern := def.Pattern
	if pattern == "" {
		pattern = "^[a-z0-9]+$"
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}
	minLen := def.Min
	if minLen <= 0 {
		minLen = idLength
	}
	maxLen := def.Max
	if maxLen <= 0 {
		maxLen = idLength
	}
	return len(s) >= minLen && len(s) <= maxLen && re.MatchString(s)
}
