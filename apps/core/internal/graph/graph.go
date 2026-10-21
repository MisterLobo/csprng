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
//
// # AGE session prerequisites
//
// AGE's SQL parser hooks — which recognise the `CREATE GRAPH` / `DROP GRAPH`
// utility syntax and the `cypher()` set-returning function — are installed
// only once the age shared library is loaded into the backend process. The
// library loads as a side effect of calling any AGE C function; it does NOT
// load from a catalog read, and `LOAD 'age'` is unavailable because it
// requires superuser while the application role is NOSUPERUSER.
//
// The library load and `SET search_path = ag_catalog, ...` are both
// session-scoped, while a Bun pool hands a different connection to each
// query. Every AGE statement below therefore runs inside a transaction —
// which pins one connection — with the prerequisites applied first via
// ageSessionSetup.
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
// The graph name is graph_tenant_{tenant_slug} — prefixed to avoid
// conflict with the tenant domain schema (tenant_{tenant_slug}), which
// holds the relational tables. AGE creates a separate schema for the
// graph.
//
// The argument is the tenant ROW's SLUG (TKT-291), never the tenant's
// UUID: every tenant-scoped resource is named by its slug, so a UUID
// here names a graph that does not exist. The write-path helpers in
// schema.go keep their own parameter names for the same reason — the
// projection stamps the slug too.
func GraphName(tenantSlug string) string {
	return "graph_tenant_" + tenantSlug
}

// ageSessionSetup applies the session-scoped prerequisites that every AGE
// statement needs, to the connection pinned by tx:
//
//  1. `SET search_path = ag_catalog, "$user", public` — AGE's internal SQL,
//     and the agtype return columns of cypher(), resolve unqualified names
//     such as the graphid_ops operator class from ag_catalog.
//
//  2. `SELECT ag_catalog.agtype_build_map()` — a cheap AGE C function whose
//     call loads the age shared library into the backend and installs AGE's
//     SQL parser hooks. Without it, `CREATE GRAPH` fails with
//     "syntax error at or near GRAPH" and `cypher()` fails with
//     "unhandled cypher(cstring) function call". `LOAD 'age'` would do the
//     same but requires superuser, which the application role lacks.
//
// Both are session-scoped; running them inside the caller's transaction is
// what pins them to the same connection as the AGE statement that follows.
func ageSessionSetup(ctx context.Context, tx bun.Tx) error {
	if _, err := tx.ExecContext(ctx, `SET search_path = ag_catalog, "$user", public`); err != nil {
		return fmt.Errorf("set search_path: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT ag_catalog.agtype_build_map()`); err != nil {
		return fmt.Errorf("load age library: %w", err)
	}
	return nil
}

// CreateGraph creates the per-tenant named graph if it does not exist.
// It is idempotent: re-running on an existing graph is a no-op.
//
// The graph is created with the ag_catalog.create_graph() function rather
// than the `CREATE GRAPH` utility command: the utility syntax is only
// recognised once AGE's parser hook is loaded, whereas the function call
// loads the library itself and is safe on a fresh connection.
//
// Placeholder note: bun interpolates only `?` placeholders, so the existence
// check uses `?` (not `$1`).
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

	// create_graph() is not idempotent, so we only run it if the graph is absent.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := ageSessionSetup(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, "SELECT ag_catalog.create_graph(?)", graphName); err != nil {
		return fmt.Errorf("create graph: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// DropGraph drops the per-tenant named graph if it exists.
//
// Like CreateGraph it uses the ag_catalog.drop_graph() function rather than
// the `DROP GRAPH` utility command, which is only recognised once AGE's
// parser hook is loaded.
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

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := ageSessionSetup(ctx, tx); err != nil {
		return err
	}

	// drop_graph(graph_name, cascade) — cascade removes the graph's label tables.
	if _, err := tx.ExecContext(ctx, "SELECT ag_catalog.drop_graph(?, true)", graphName); err != nil {
		return fmt.Errorf("drop graph: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// WarmUpAgeHook loads the AGE extension's parser hooks into the current
// session. It is a best-effort public entry point for callers that need to
// prime a connection before issuing AGE statements outside the helpers here.
//
// It runs on a pooled connection of its own, so it does NOT prime the
// connection a later AGE statement will use; the statement helpers in this
// package call ageSessionSetup inside their own transaction for exactly that
// reason. Use this only when you control the connection (an explicit
// transaction or a dedicated *sql.Conn).
func WarmUpAgeHook(ctx context.Context, db *bun.DB) error {
	// Calling an AGE C function loads the age shared library and installs the
	// parser hooks. agtype_build_map() is the cheapest such call.
	if _, err := db.ExecContext(ctx, `SELECT ag_catalog.agtype_build_map()`); err != nil {
		// If AGE is not installed the warm-up is a no-op.
		return nil
	}
	return nil
}

// quoteIdent quotes a Postgres identifier.
func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
