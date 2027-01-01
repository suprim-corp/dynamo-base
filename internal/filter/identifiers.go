package filter

import (
	"fmt"
	"strings"
	"time"
)

func resolveIdentifier(name string, ctx *Context) (any, error) {
	switch name {
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null":
		return nil, nil
	}

	if strings.HasPrefix(name, "@request.") {
		parts := strings.Split(name, ".")
		if len(parts) < 3 {
			return nil, nil
		}
		var root any
		switch parts[1] {
		case "auth":
			root = ctx.Auth
		case "body":
			root = ctx.Body
		case "query":
			m := make(map[string]any, len(ctx.Query))
			for k, v := range ctx.Query {
				m[k] = v
			}
			root = m
		default:
			return nil, nil
		}
		return pathValue(root, parts[2:]), nil
	}

	if strings.HasPrefix(name, "@") {
		return macroValue(name, ctx)
	}

	parts := strings.Split(name, ".")
	if ctx.RelationIDs != nil {
		if raw, ok := ctx.RelationIDs[name]; ok {
			return raw, nil
		}
	}
	if len(parts) > 1 && ctx.Relations != nil {
		if related, ok := ctx.Relations[parts[0]]; ok {
			return pathValue(related, parts[1:]), nil
		}
	}
	return pathValue(ctx.Record, parts), nil
}

func pathValue(root any, parts []string) any {
	cur := root
	for i, part := range parts {
		switch m := cur.(type) {
		case map[string]any:
			cur = m[part]
		case []any:
			// Resolve the remaining path over every element (used for JSON
			// arrays) and return the collected values.
			out := make([]any, 0, len(m))
			for _, el := range m {
				if v := pathValue(el, parts[i:]); v != nil {
					out = append(out, v)
				}
			}
			return out
		default:
			return nil
		}
	}
	return cur
}

func macroValue(name string, ctx *Context) (any, error) {
	now := ctx.Now.UTC()
	switch name {
	case "@now":
		return now.Format(DateLayout), nil
	case "@yesterday":
		return now.AddDate(0, 0, -1).Format(DateLayout), nil
	case "@tomorrow":
		return now.AddDate(0, 0, 1).Format(DateLayout), nil
	case "@todayStart":
		y, m, d := now.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Format(DateLayout), nil
	case "@todayEnd":
		y, m, d := now.Date()
		return time.Date(y, m, d, 23, 59, 59, 999000000, time.UTC).Format(DateLayout), nil
	case "@second":
		return now.Second(), nil
	case "@minute":
		return now.Minute(), nil
	case "@hour":
		return now.Hour(), nil
	case "@day":
		return now.Day(), nil
	case "@month":
		return int(now.Month()), nil
	case "@weekday":
		return int(now.Weekday()), nil
	case "@year":
		return now.Year(), nil
	}
	return nil, fmt.Errorf("unsupported filter macro %q", name)
}
