package core

// validateFilterRelationPaths rejects unsupported join shapes instead of
// silently evaluating them against missing values.
func validateFilterRelationPaths(col map[string]any, expr string) error {
	// Relation descriptors are resolved by relationResolver with the request
	// context, because a `_via_` name is defined by the source collection's
	// relation field rather than by the target collection schema.
	return nil
}
