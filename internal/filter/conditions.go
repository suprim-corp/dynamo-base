package filter

import (
	"encoding/json"
	"strings"

	"github.com/ganigeorgiev/fexpr"
)

// Condition is a simple `field <op> literal` comparison extracted from a
// filter expression. Only conditions that are ANDed at the top level are
// returned, so pushing one down to storage can never drop matching records.
type Condition struct {
	Field string
	Op    fexpr.SignOp
	Value any
}

// Conjuncts returns the top-level AND conditions of expr that compare a plain
// record field against a literal. Expressions with a top-level OR yield no
// conditions; nested OR branches are skipped while sibling AND conditions are
// still returned. Invalid expressions return nil.
func Conjuncts(expr string) []Condition {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	groups, err := fexpr.Parse(expr)
	if err != nil {
		return nil
	}
	return collectConjuncts(groups)
}

func collectConjuncts(groups []fexpr.ExprGroup) []Condition {
	// A JoinOr at this level turns the whole clause into a disjunction; no
	// single condition is then a necessary condition of the full expression.
	for _, g := range groups {
		if g.Join == fexpr.JoinOr {
			return nil
		}
	}

	var out []Condition
	for _, g := range groups {
		switch item := g.Item.(type) {
		case fexpr.Expr:
			if c, ok := conditionFromExpr(item); ok {
				out = append(out, c)
			}
		case []fexpr.ExprGroup:
			out = append(out, collectConjuncts(item)...)
		}
	}
	return out
}

func conditionFromExpr(e fexpr.Expr) (Condition, bool) {
	if e.Left.Type != fexpr.TokenIdentifier {
		return Condition{}, false
	}
	field := e.Left.Literal
	if field == "" || strings.ContainsAny(field, ".@") {
		return Condition{}, false
	}

	var value any
	switch e.Right.Type {
	case fexpr.TokenText:
		value = e.Right.Literal
	case fexpr.TokenNumber:
		value = json.Number(e.Right.Literal)
	case fexpr.TokenIdentifier:
		switch e.Right.Literal {
		case "true":
			value = true
		case "false":
			value = false
		case "null":
			value = nil
		default:
			return Condition{}, false
		}
	default:
		return Condition{}, false
	}
	return Condition{Field: field, Op: e.Op, Value: value}, true
}
