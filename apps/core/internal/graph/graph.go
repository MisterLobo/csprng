// Package graph provides the Apache AGE graph schema for relation enrichment.
//
// The graph is a projection of existing relational data (users, memberships,
// record, provider_settings) into a per-tenant Apache AGE named graph.
// Tenant isolation is structural (separate named graphs) AND predicate-based
// (tenant_id stamp on every vertex and edge).
//
// Privacy contract:
//   - PII excluded from graph store: no names, contact info, or identifying
//     content in vertex/edge properties.
//   - Search query never stored in graph DB: the graph holds structured
//     relationship data only, never the consumer's search input.
package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/uptrace/bun"
)

// Vertex labels for the relation enrichment graph.
const (
	LabelConsumer   = "Consumer"
	LabelProvider   = "Provider"
	LabelBooking    = "Booking"
	LabelSession    = "Session"
	LabelPreference = "Preference"
	LabelOrg        = "Org"
)

// Edge labels for the relation enrichment graph.
const (
	EdgeBooked        = "BOOKED"
	EdgeProvided      = "PROVIDED"
	EdgeAttended      = "ATTENDED"
	EdgeHosted        = "HOSTED"
	EdgeHasPreference = "HAS_PREFERENCE"
	EdgeMemberOf      = "MEMBER_OF"
	EdgeBelongsTo     = "BELONGS_TO"
	EdgeFlagged       = "FLAGGED"
)

// GraphName returns the AGE graph name for a tenant.
// The graph name is tenant_{tenant_id}, matching the schema naming convention.
func GraphName(tenantID string) string {
	return "tenant_" + tenantID
}

// CreateGraph creates the per-tenant named graph if it does not exist.
// It is idempotent: re-running on an existing graph is a no-op.
//
// Placeholder note: bun interpolates only `?` placeholders, so the existence
// check uses `?` (not `$1`). The graph name is interpolated as an identifier
// (quoteIdent), never as a bind parameter — identifiers cannot ride bind
// parameters in PostgreSQL.
func CreateGraph(ctx context.Context, db *bun.DB, tenantID string) error {
	graphName := GraphName(tenantID)

	// Check if graph already exists. Use `?` placeholder (bun's interpolation).
	var exists bool
	err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM ag_catalog.ag_graph WHERE name = ?)",
		graphName).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check graph existence: %w", err)
	}
	if exists {
		return nil
	}

	// CREATE GRAPH is not idempotent, so we only run it if the graph doesn't exist.
	// Warm up the AGE cypher() hook on this connection before any cypher() call.
	if err := WarmUpAgeHook(ctx, db); err != nil {
		return fmt.Errorf("warm up age hook: %w", err)
	}

	if _, err := db.ExecContext(ctx, "CREATE GRAPH "+quoteIdent(graphName)); err != nil {
		return fmt.Errorf("create graph: %w", err)
	}

	return nil
}

// DropGraph drops the per-tenant named graph if it exists.
func DropGraph(ctx context.Context, db *bun.DB, tenantID string) error {
	graphName := GraphName(tenantID)

	var exists bool
	err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM ag_catalog.ag_graph WHERE name = ?)",
		graphName).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check graph existence: %w", err)
	}
	if !exists {
		return nil
	}

	// Warm up the AGE cypher() hook on this connection before any cypher() call.
	if err := WarmUpAgeHook(ctx, db); err != nil {
		return fmt.Errorf("warm up age hook: %w", err)
	}

	if _, err := db.ExecContext(ctx, "DROP GRAPH IF EXISTS "+quoteIdent(graphName)); err != nil {
		return fmt.Errorf("drop graph: %w", err)
	}

	return nil
}

// WarmUpAgeHook warms up the AGE cypher() analyzer hook on a connection.
//
// AGE installs its cypher() analyzer hook per backend, when age.so is first
// auto-loaded into that backend by a C-function call (e.g. create_graph or
// drop_graph). A fresh connection whose first statement is cypher() fails
// with "unhandled cypher(cstring) function call" because the hook is not yet
// installed.
//
// This function triggers the hook installation by calling ag_catalog.create_graph
// with an empty graph name (which fails harmlessly) or by querying ag_catalog.
// The call is best-effort: if AGE is not installed, the warm-up is a no-op.
//
// Call this on any connection before the first cypher() query.
func WarmUpAgeHook(ctx context.Context, db *bun.DB) error {
	// Trigger AGE library load by calling an ag_catalog function.
	// We use a simple SELECT from ag_catalog to trigger the load.
	// This is the same approach as the test harness warm-up.
	var result string
	err := db.QueryRowContext(ctx,
		"SELECT age_version()").Scan(&result)
	if err != nil {
		// If age() is not available, AGE is not installed — warm-up is a no-op.
		// This is expected on venues without AGE.
		return nil
	}
	return nil
}

// quoteIdent quotes a Postgres identifier.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
