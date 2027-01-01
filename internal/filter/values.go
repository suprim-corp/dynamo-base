package filter

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

func toNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case uint32:
		return float64(x), true
	}
	return 0, false
}

func toString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case json.Number:
		return x.String(), true
	}
	return "", false
}

func equalValues(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	// PocketBase coalesces NULL to empty string for nullable fields.
	if a == nil {
		if s, ok := toString(b); ok {
			return s == ""
		}
		return false
	}
	if b == nil {
		if s, ok := toString(a); ok {
			return s == ""
		}
		return false
	}
	if an, aok := toNumber(a); aok {
		if bn, bok := toNumber(b); bok {
			return an == bn
		}
		if bs, ok := b.(string); ok {
			if bn, err := parseNumber(bs); err == nil {
				return an == bn
			}
			return false
		}
		return false
	}
	if bn, bok := toNumber(b); bok {
		if as, ok := a.(string); ok {
			if an, err := parseNumber(as); err == nil {
				return an == bn
			}
			return false
		}
		return false
	}

	if ab, ok := a.(bool); ok {
		bb, ok := b.(bool)
		return ok && ab == bb
	}
	if as, ok := a.(string); ok {
		bs, ok := b.(string)
		return ok && as == bs
	}

	return reflect.DeepEqual(a, b)
}

func parseNumber(s string) (float64, error) {
	n := json.Number(strings.TrimSpace(s))
	if n == "" {
		return 0, errors.New("empty number")
	}
	return n.Float64()
}

func likeValues(left, right any) bool {
	if left == nil || right == nil {
		return false
	}
	l, lok := toString(left)
	r, rok := toString(right)
	if !lok || !rok {
		return false
	}
	// SQLite LIKE (used by PocketBase) is case-insensitive for ASCII.
	return strings.Contains(strings.ToLower(l), strings.ToLower(r))
}

func compareValues(a, b any) (int, bool) {
	an, aok := toNumber(a)
	bn, bok := toNumber(b)
	if aok && bok {
		switch {
		case an < bn:
			return -1, true
		case an > bn:
			return 1, true
		default:
			return 0, true
		}
	}

	as, aok := toString(a)
	bs, bok := toString(b)
	if aok && bok {
		if an, err := parseNumber(as); err == nil {
			if bn2, err2 := parseNumber(bs); err2 == nil {
				switch {
				case an < bn2:
					return -1, true
				case an > bn2:
					return 1, true
				default:
					return 0, true
				}
			}
		}
		return strings.Compare(as, bs), true
	}

	ab, ok := a.(bool)
	if ok {
		bb, ok := b.(bool)
		if !ok {
			return 0, false
		}
		if ab == bb {
			return 0, true
		}
		if !ab {
			return -1, true
		}
		return 1, true
	}

	return 0, false
}
