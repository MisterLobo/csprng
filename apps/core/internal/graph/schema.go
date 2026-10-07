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
func ensureLabel(ctx context.Context, db *bun.DB, graphName, labelName, labelType string) error {
	// Check if label already exists
	var exists bool
	err := db.QueryRowContext(ctx,
		"SELECT EXISTS (SELECT 1 FROM ag_catalog.ag_label WHERE name = $1 AND graph = (SELECT oid FROM ag_catalog.ag_graph WHERE name = $2))",
		labelName, graphName).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check label existence: %w", err)
	}
	if exists {
		return nil
	}

	// Create the label
	var query string
	if labelType == "vertex" {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE (:%s) $$) as (agtype)", graphName, labelName)
	} else {
		query = fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE ()-[:%s]->() $$) as (agtype)", graphName, labelName)
	}

	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("create %s label %s: %w", labelType, labelName, err)
	}

	return nil
}

// InsertVertex inserts a vertex into the graph with the given label and properties.
func InsertVertex(ctx context.Context, db *bun.DB, tenantID, label string, properties map[string]interface{}) error {
	graphName := GraphName(tenantID)

	// Build the Cypher query
	props := buildProperties(properties)
	query := fmt.Sprintf("SELECT * FROM cypher('%s', $$ CREATE (v:%s %s) RETURN v $$) as (v agtype)", graphName, label, props)

	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("insert vertex %s: %w", label, err)
	}

	return nil
}

// InsertEdge inserts an edge between two vertices with the given label and properties.
func InsertEdge(ctx context.Context, db *bun.DB, tenantID, label string, fromID, toID string, idField string, properties map[string]interface{}) error {
	graphName := GraphName(tenantID)

	// Build the Cypher query
	props := buildProperties(properties)
	query := fmt.Sprintf(
		"SELECT * FROM cypher('%s', $$ MATCH (a), (b) WHERE a.%s = $1 AND b.%s = $2 CREATE (a)-[e:%s %s]->(b) RETURN e $$) as (e agtype)",
		graphName, idField, idField, label, props,
	)

	if _, err := db.ExecContext(ctx, query, fromID, toID); err != nil {
		return fmt.Errorf("insert edge %s: %w", label, err)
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
