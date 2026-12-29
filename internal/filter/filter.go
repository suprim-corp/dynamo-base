// Package filter evaluates PocketBase-compatible `fexpr` filter and sort
// expressions against in-memory records.
package filter

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/ganigeorgiev/fexpr"
)

// DateLayout matches PocketBase's default DateTime serialization.
const DateLayout = "2006-01-02 15:04:05.000Z"

// Context carries the record, the request data and the time used to resolve
// identifiers in an expression.
type Context struct {
	Record map[string]any
	Auth   map[string]any
	Body   map[string]any
	Query  map[string]string
	Now    time.Time
}

// Match parses and evaluates a filter expression against the provided context.
func Match(expr string, ctx *Context) (bool, error) {
	if strings.TrimSpace(expr) == "" {
		return true, nil
	}

	groups, err := fexpr.Parse(expr)
	if err != nil {
		return false, fmt.Errorf("invalid filter expression: %w", err)
	}
	if len(groups) == 0 {
		return true, nil
	}
	if ctx == nil {
		ctx = &Context{}
	}
	if ctx.Now.IsZero() {
		ctx.Now = time.Now()
	}

	return evalGroups(groups, ctx)
}

// Validate checks that expr is a parsable filter expression.
func Validate(expr string) error {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	if _, err := fexpr.Parse(expr); err != nil {
		return fmt.Errorf("invalid filter expression: %w", err)
	}
	return nil
}

func evalGroups(groups []fexpr.ExprGroup, ctx *Context) (bool, error) {
	// fexpr groups carry the join operator that precedes them. AND binds
	// tighter than OR, matching PocketBase's SQL generation.
	var or, and bool = false, true
	for _, g := range groups {
		if g.Join == fexpr.JoinOr {
			or = or || and
			and = true
		}
		v, err := evalItem(g.Item, ctx)
		if err != nil {
			return false, err
		}
		and = and && v
	}
	return or || and, nil
}

func evalItem(item any, ctx *Context) (bool, error) {
	switch v := item.(type) {
	case fexpr.Expr:
		return evalExpr(v, ctx)
	case []fexpr.ExprGroup:
		return evalGroups(v, ctx)
	case fexpr.ExprGroup:
		return evalItem(v.Item, ctx)
	default:
		return false, fmt.Errorf("unsupported filter item %T", item)
	}
}

func evalExpr(e fexpr.Expr, ctx *Context) (bool, error) {
	left, err := resolveToken(e.Left, ctx)
	if err != nil {
		return false, err
	}
	right, err := resolveToken(e.Right, ctx)
	if err != nil {
		return false, err
	}
	return applyOp(e.Op, left, right), nil
}

func resolveToken(t fexpr.Token, ctx *Context) (any, error) {
	switch t.Type {
	case fexpr.TokenText:
		return t.Literal, nil
	case fexpr.TokenNumber:
		return json.Number(t.Literal), nil
	case fexpr.TokenIdentifier:
		return resolveIdentifier(t.Literal, ctx)
	case fexpr.TokenFunction:
		return nil, fmt.Errorf("unsupported filter function %q", t.Literal)
	default:
		return nil, fmt.Errorf("unsupported filter token %q", t.Literal)
	}
}
