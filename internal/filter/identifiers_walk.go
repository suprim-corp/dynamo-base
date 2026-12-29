package filter

import (
	"strings"

	"github.com/ganigeorgiev/fexpr"
)

// Identifiers returns every identifier literal referenced by expr, without
// duplicates and in encounter order. Invalid expressions return nil.
func Identifiers(expr string) []string {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	groups, err := fexpr.Parse(expr)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	var walkItem func(any)
	walkItem = func(item any) {
		switch v := item.(type) {
		case fexpr.Expr:
			for _, tok := range []fexpr.Token{v.Left, v.Right} {
				if tok.Type == fexpr.TokenIdentifier && tok.Literal != "" && !seen[tok.Literal] {
					seen[tok.Literal] = true
					out = append(out, tok.Literal)
				}
			}
		case []fexpr.ExprGroup:
			walkGroups(v, walkItem)
		case fexpr.ExprGroup:
			walkItem(v.Item)
		}
	}
	walkGroups(groups, walkItem)
	return out
}

func walkGroups(groups []fexpr.ExprGroup, walkItem func(any)) {
	for _, g := range groups {
		walkItem(g.Item)
	}
}
