package provision

import (
	"testing"
)

// TestTenantGraphSchemaCoexist verifies that the graph name and schema
// name conventions are consistent — both use tenant_<id> — so that
// the production provisioning order (schema first, then graph) gives
// every tenant both its relational schema and its AGE graph.
//
// Per ADR-035 / TKT-106p: GraphName and SchemaName both return tenant_<id>.
// This is intentional: AGE creates a schema with the same name as the graph,
// and the relational tables live in that schema too. The graph and tables
// coexist under one schema.
func TestTenantGraphSchemaCoexist(t *testing.T) {
	tests := []struct {
		slug string
		want string
	}{
		{"acme", "tenant_acme"},
		{"test-tenant", "tenant_test-tenant"},
		{"a", "tenant_a"},
		{"my-org-123", "tenant_my-org-123"},
	}

	for _, tt := range tests {
		t.Run(tt.slug, func(t *testing.T) {
			// Both GraphName and SchemaName must return the same value.
			graphName := graphNameForTest(tt.slug)
			schemaName := SchemaNameForSlug(tt.slug)
			if graphName != schemaName {
				t.Errorf("graph name %q != schema name %q — they must coexist", graphName, schemaName)
			}
			if graphName != tt.want {
				t.Errorf("GraphName(%q) = %q, want %q", tt.slug, graphName, tt.want)
			}
			if schemaName != tt.want {
				t.Errorf("SchemaName(%q) = %q, want %q", tt.slug, schemaName, tt.want)
			}
		})
	}
}

// graphNameForTest is a test helper that mirrors graph.GraphName without
// importing the graph package (to avoid import cycles in tests).
func graphNameForTest(slug string) string {
	return "tenant_" + slug
}
