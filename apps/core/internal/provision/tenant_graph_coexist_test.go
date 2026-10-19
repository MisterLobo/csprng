package provision

import (
	"testing"

	"github.com/csprng/core/internal/graph"
	"github.com/csprng/core/internal/models"
)

// TestTenantGraphSchemaCoexist verifies that the AGE named graph and the
// relational tenant schema of one tenant carry DISTINCT names, so both can
// exist at the same time.
//
// The two names used to be the same (`tenant_<id>`), and that was fatal:
// Apache AGE's create_graph(name) creates a Postgres schema named after the
// graph and fails when that schema already exists — and the tenant's
// relational schema always exists — so graph creation could never succeed
// on a clean tenant, and drop_graph(name, cascade) would have destroyed the
// tenant's relational tables. The convention is now two names:
// `graph_tenant_<id>` for the AGE graph, `tenant_<id>` for the relational
// schema.
//
// This test calls the REAL graph.GraphName and models.SchemaName. It
// previously used a local mirror of the graph name ("tenant_" + slug), which
// is why it passed unchanged through the rename and could never detect
// convention drift; the stated reason for the mirror (avoiding import
// cycles) did not hold — internal/provision already imports internal/graph,
// and internal/graph imports no csprng package.
func TestTenantGraphSchemaCoexist(t *testing.T) {
	tests := []struct {
		slug       string
		wantGraph  string
		wantSchema string
	}{
		{"acme", "graph_tenant_acme", "tenant_acme"},
		{"test-tenant", "graph_tenant_test-tenant", "tenant_test-tenant"},
		{"a", "graph_tenant_a", "tenant_a"},
		{"my-org-123", "graph_tenant_my-org-123", "tenant_my-org-123"},
	}

	for _, tt := range tests {
		t.Run(tt.slug, func(t *testing.T) {
			graphName := graph.GraphName(tt.slug)
			schemaName := SchemaNameForSlug(tt.slug)

			// The two must NOT be the same name: AGE creates a schema
			// named after the graph, so a shared name collides with the
			// tenant's relational schema.
			if graphName == schemaName {
				t.Errorf("graph name %q == schema name %q — the AGE graph and the relational schema must use distinct names", graphName, schemaName)
			}
			if graphName != tt.wantGraph {
				t.Errorf("graph.GraphName(%q) = %q, want %q", tt.slug, graphName, tt.wantGraph)
			}
			if schemaName != tt.wantSchema {
				t.Errorf("SchemaNameForSlug(%q) = %q, want %q", tt.slug, schemaName, tt.wantSchema)
			}

			// The relational name must also agree with the canonical
			// source of truth (models.SchemaName), so the two spellings
			// cannot drift apart.
			canonical, err := models.SchemaName(tt.slug)
			if err != nil {
				t.Fatalf("models.SchemaName(%q): %v", tt.slug, err)
			}
			if canonical != schemaName {
				t.Errorf("models.SchemaName(%q) = %q, want %q (SchemaNameForSlug disagrees with the canonical name)", tt.slug, canonical, schemaName)
			}
		})
	}
}
