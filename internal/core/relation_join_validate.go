package core

import (
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/filter"
)

// validateFilterRelationPaths rejects unsupported join shapes instead of
// silently evaluating them against missing values.
func validateFilterRelationPaths(col map[string]any, expr string) error {
	for _, ident := range filter.Identifiers(expr) {
		if strings.HasPrefix(ident, "@") {
			continue
		}
		parts := strings.Split(ident, ".")
		if len(parts) < 2 {
			continue
		}
		first := parts[0]
		if strings.Contains(first, "_via_") {
			return &ValidationError{Fields: map[string]string{
				"filter": "Back-relation filters are not supported.",
			}}
		}
		if f, ok := fieldByName(col, first); ok && f.Type == "relation" && len(parts) > 2 {
			return &ValidationError{Fields: map[string]string{
				"filter": "Multi-hop relation filters are not supported.",
			}}
		}
	}
	return nil
}
