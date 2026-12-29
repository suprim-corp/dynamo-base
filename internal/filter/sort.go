package filter

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	ErrInvalidSort   = fmt.Errorf("invalid sort expression")
	sortFieldPattern = regexp.MustCompile(`^[A-Za-z0-9_@][A-Za-z0-9_.:@-]*$`)
)

// SortField is a single parsed sort expression.
type SortField struct {
	Name string
	Desc bool
}

// ParseSort parses a PocketBase sort string such as "-created,title".
func ParseSort(spec string) ([]SortField, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, nil
	}

	parts := strings.Split(spec, ",")
	if len(parts) > 8 {
		return nil, fmt.Errorf("%w: max sort expressions limit reached", ErrInvalidSort)
	}

	out := make([]SortField, 0, len(parts))
	for _, raw := range parts {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		var sf SortField
		if strings.HasPrefix(raw, "-") {
			sf.Desc = true
			raw = raw[1:]
		} else if strings.HasPrefix(raw, "+") {
			raw = raw[1:]
		}
		if raw == "" || !sortFieldPattern.MatchString(raw) {
			return nil, fmt.Errorf("%w: invalid sort field %q", ErrInvalidSort, raw)
		}
		sf.Name = raw
		out = append(out, sf)
	}
	return out, nil
}

// SortRecords sorts records in place according to the provided sort spec.
func SortRecords(records []map[string]any, spec string) error {
	fields, err := ParseSort(spec)
	if err != nil {
		return err
	}
	if len(fields) == 0 {
		return nil
	}

	sort.SliceStable(records, func(i, j int) bool {
		for _, f := range fields {
			a := pathValue(records[i], strings.Split(f.Name, "."))
			b := pathValue(records[j], strings.Split(f.Name, "."))
			cmp := sortCompare(a, b)
			if cmp == 0 {
				continue
			}
			if f.Desc {
				return cmp > 0
			}
			return cmp < 0
		}
		return false
	})
	return nil
}

func sortCompare(a, b any) int {
	if a == nil && b == nil {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if cmp, ok := compareValues(a, b); ok {
		return cmp
	}
	as, aok := toString(a)
	bs, bok := toString(b)
	if aok && bok {
		return strings.Compare(as, bs)
	}
	// Fallback keeps sorting total for unexpected JSON values.
	return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
}
