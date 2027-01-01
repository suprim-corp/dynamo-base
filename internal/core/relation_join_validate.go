package core

import "context"

// validateFilterRelationPaths rejects unsupported join shapes instead of
// silently evaluating them against missing values.
func validateFilterRelationPaths(ctx context.Context, app *App, col map[string]any, expr string) error {
	resolver := newRelationResolver(app)
	for _, path := range relationPathIdentifiers(expr) {
		if err := resolver.validatePath(ctx, col, path, "filter"); err != nil {
			return err
		}
	}
	return nil
}
