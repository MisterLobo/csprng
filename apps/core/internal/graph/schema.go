package graph

import (
	"context"
	"fmt"
	"strings"

	"github.com/uptrace/bun"
)

// VertexLabel defines a graph vertex label and its properties.
type VertexLabel struct {
	Name       string
	Properties []string
}

// EdgeLabel defines a graph edge label, its from/to vertex labels, and properties.
type EdgeLabel struct {
	Name       string
	From       string
	To         string
	Properties []string
}

// VertexLabels returns all vertex labels for the relation enrichment graph.
func VertexLabels() []VertexLabel {
	return []VertexLabel{
		{
			Name:       LabelConsumer,
			Properties: []string{"consumer_id", "tenant_id"},
		},
		{
			Name:       LabelProvider,
			Properties: []string{"provider_id", "tenant_id"},
		},
		{
			Name:       LabelBooking,
			Properties: []string{"booking_id", "tenant_id", "created_at"},
		},
		{
			Name:       LabelSession,
			Properties: []string{"session_id", "tenant_id", "ended_at"},
		},
		{
			Name:       LabelPreference,
			Properties: []string{"preference_id", "tenant_id", "category", "value"},
		},
		{
			Name:       LabelOrg,
			Properties: []string{"org_id", "tenant_id"},
		},
	}
}

// EdgeLabels returns all edge labels for the relation enrichment graph.
func EdgeLabels() []EdgeLabel {
	return []EdgeLabel{
		{
			Name:       EdgeBooked,
			From:       LabelConsumer,
			To:         LabelBooking,
			Properties: []string{"tenant_id", "booked_at"},
		},
		{
			Name:       EdgeProvided,
			From:       LabelProvider,
			To:         LabelBooking,
			Properties: []string{"tenant_id", "role"},
		},
		{
			Name:       EdgeAttended,
			From:       LabelConsumer,
			To:         LabelSession,
			Properties: []string{"tenant_id", "rating"},
		},
		{
			Name:       EdgeHosted,
			From:       LabelProvider,
			To:         LabelSession,
			Properties: []string{"tenant_id"},
		},
		{
			Name:       EdgeHasPreference,
			From:       LabelConsumer,
			To:         LabelPreference,
			Properties: []string{"tenant_id", "opted_in_at"},
		},
		{
			Name:       EdgeMemberOf,
			From:       LabelConsumer,
			To:         LabelOrg,
			Properties: []string{"tenant_id", "role"},
		},
		{
			Name:       EdgeBelongsTo,
			From:       LabelProvider,
			To:         LabelOrg,
			Properties: []string{"tenant_id", "role"},
		},
		{
			Name:       EdgeFlagged,
			From:       LabelConsumer,
			To:         LabelProvider,
			Properties: []string{"tenant_id", "reason", "created_at"},
		},
	}
}

// EnsureSchema creates all vertex and edge labels in the graph if they do not exist.
// In Apache AGE, labels are created implicitly when vertices/edges are inserted,
// but explicit creation ensures the schema is visible and queryable.
func EnsureSchema(ctx context.Context, db *bun.DB, tenantID string) error {
	graphName := GraphName(tenantID)

	// Create vertex labels
	for _, vl := range VertexLabels() {
		if err := ensureLabel(ctx, db, graphName, vl.Name, "vertex"); err != nil {
			return fmt.Errorf("ensure vertex label %s: %w", vl.Name, err)
		}
	}

	// Create edge labels
	for _, el := range EdgeLabels() {
		if err := ensureLabel(ctx, db, graphName, el.Name, "edge"); err != nil {
			return fmt.Errorf("ensure edge label %s: %w", el.Name, err)
		}
	}

	return nil
}

// ensureLabel creates a vertex or edge label if it does not exist.
// The label is created unconditionally (no catalog read) because a freshly
// created graph is label-free by construction — no catalog read is needed.
// Values are inlined as identifiers (not bind parameters) because PostgreSQL
// does not support bind parameters for identifiers.
func ensureLabel(ctx context.Context, db *bun.DB, graphName, labelName, labelType string) error {
	// Create the label. Use a full column definition "as (r agtype)" —
	// a bare "as (agtype)" alias is a syntax error on AGE 1.8's
	// SETOF-record cypher.
	var query string
	if labelType == "vertex" {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE (:%s) $$) as (r agtype)", graphName, labelName)
	} else {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE ()-[:%s]->() $$) as (r agtype)", graphName, labelName)
	}

	// AGE cypher() needs AGE's parser hooks loaded and ag_catalog on the
	// search_path; both are session-scoped, so apply them inside a
	// transaction that pins one connection. See ageSessionSetup.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := ageSessionSetup(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, query); err != nil {
		// "already exists" is idempotent — a re-run is a no-op.
		if strings.Contains(err.Error(), "already exists") {
			return nil
		}
		return fmt.Errorf("create %s label %s: %w", labelType, labelName, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// InsertVertex inserts a vertex into the graph with the given label and properties.
// It uses MERGE to ensure idempotency: re-running with the same properties
// will not create duplicate vertices.
func InsertVertex(ctx context.Context, db *bun.DB, tenantID, label string, properties map[string]interface{}) error {
	graphName := GraphName(tenantID)

	// Build the Cypher query using MERGE for idempotency
	props := buildProperties(properties)
	query := fmt.Sprintf("SELECT * FROM cypher('%s', $$ MERGE (v:%s %s) RETURN v $$) as (v agtype)", graphName, label, props)

	// AGE cypher() needs AGE's parser hooks loaded and ag_catalog on the
	// search_path; both are session-scoped, so apply them inside a
	// transaction that pins one connection. See ageSessionSetup.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := ageSessionSetup(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("insert vertex %s: %w", label, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// InsertEdge inserts an edge between two vertices with the given label and properties.
// Values are inlined as Cypher literals — no SQL parameters cross the driver
// (bun cannot interpolate placeholders inside dollar-quoted strings).
func InsertEdge(ctx context.Context, db *bun.DB, tenantID, label string, fromID, toID string, idField string, properties map[string]interface{}) error {
	graphName := GraphName(tenantID)

	// Build the Cypher query with inlined values
	props := buildProperties(properties)
	query := fmt.Sprintf(
		"SELECT * FROM cypher('%s', $$ MATCH (a), (b) WHERE a.%s = %s AND b.%s = %s CREATE (a)-[e:%s %s]->(b) RETURN e $$) as (e agtype)",
		graphName, idField, cypherLit(fromID), idField, cypherLit(toID), label, props,
	)

	// AGE cypher() needs AGE's parser hooks loaded and ag_catalog on the
	// search_path; both are session-scoped, so apply them inside a
	// transaction that pins one connection. See ageSessionSetup.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	if err := ageSessionSetup(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("insert edge %s: %w", label, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}

	return nil
}

// buildProperties builds a Cypher property map string from a Go map.
func buildProperties(properties map[string]interface{}) string {
	if len(properties) == 0 {
		return "{}"
	}

	var parts []string
	for k, v := range properties {
		parts = append(parts, fmt.Sprintf("%s: %s", k, formatValue(v)))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// formatValue formats a Go value as a Cypher literal.
func formatValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return "'" + strings.ReplaceAll(val, "'", "\\'") + "'"
	case int, int32, int64, float64:
		return fmt.Sprintf("%v", val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		return "'" + strings.ReplaceAll(fmt.Sprintf("%v", val), "'", "\\'") + "'"
	}
}
