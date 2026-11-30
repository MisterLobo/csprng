package graph

import (
	"context"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// TestGraphName verifies the graph naming convention.
func TestGraphName(t *testing.T) {
	tests := []struct {
		tenantID string
		want     string
	}{
		{"acme", "graph_tenant_acme"},
		{"test-tenant", "graph_tenant_test-tenant"},
		{"a", "graph_tenant_a"},
	}
	for _, tt := range tests {
		t.Run(tt.tenantID, func(t *testing.T) {
			if got := GraphName(tt.tenantID); got != tt.want {
				t.Errorf("GraphName(%q) = %q, want %q", tt.tenantID, got, tt.want)
			}
		})
	}
}

// TestVertexLabels verifies all vertex labels are defined.
func TestVertexLabels(t *testing.T) {
	labels := VertexLabels()
	expected := []string{LabelConsumer, LabelProvider, LabelBooking, LabelSession, LabelPreference, LabelOrg}

	if len(labels) != len(expected) {
		t.Fatalf("VertexLabels() returned %d labels, want %d", len(labels), len(expected))
	}

	for i, label := range labels {
		if label.Name != expected[i] {
			t.Errorf("VertexLabels()[%d].Name = %q, want %q", i, label.Name, expected[i])
		}
		if len(label.Properties) == 0 {
			t.Errorf("VertexLabels()[%d] (%s) has no properties", i, label.Name)
		}
	}
}

// TestEdgeLabels verifies all edge labels are defined.
func TestEdgeLabels(t *testing.T) {
	labels := EdgeLabels()
	expected := []string{EdgeBooked, EdgeProvided, EdgeAttended, EdgeHosted, EdgeHasPreference, EdgeMemberOf, EdgeBelongsTo, EdgeFlagged}

	if len(labels) != len(expected) {
		t.Fatalf("EdgeLabels() returned %d labels, want %d", len(labels), len(expected))
	}

	for i, label := range labels {
		if label.Name != expected[i] {
			t.Errorf("EdgeLabels()[%d].Name = %q, want %q", i, label.Name, expected[i])
		}
		if len(label.Properties) == 0 {
			t.Errorf("EdgeLabels()[%d] (%s) has no properties", i, label.Name)
		}
	}
}

// TestEdgeLabelsTenantStamp verifies every edge label carries tenant_id.
func TestEdgeLabelsTenantStamp(t *testing.T) {
	for _, el := range EdgeLabels() {
		found := false
		for _, prop := range el.Properties {
			if prop == "tenant_id" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("EdgeLabels() %s missing tenant_id property", el.Name)
		}
	}
}

// TestVertexLabelsTenantStamp verifies every vertex label carries tenant_id.
func TestVertexLabelsTenantStamp(t *testing.T) {
	for _, vl := range VertexLabels() {
		found := false
		for _, prop := range vl.Properties {
			if prop == "tenant_id" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("VertexLabels() %s missing tenant_id property", vl.Name)
		}
	}
}

// TestBuildProperties verifies Cypher property map building.
func TestBuildProperties(t *testing.T) {
	tests := []struct {
		name       string
		properties map[string]interface{}
		want       string
	}{
		{
			name:       "empty",
			properties: map[string]interface{}{},
			want:       "{}",
		},
		{
			name:       "single string",
			properties: map[string]interface{}{"key": "value"},
			want:       "{key: 'value'}",
		},
		{
			name:       "single int",
			properties: map[string]interface{}{"count": 42},
			want:       "{count: 42}",
		},
		{
			name:       "bool true",
			properties: map[string]interface{}{"active": true},
			want:       "{active: true}",
		},
		{
			name:       "bool false",
			properties: map[string]interface{}{"active": false},
			want:       "{active: false}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildProperties(tt.properties)
			if got != tt.want {
				t.Errorf("buildProperties(%v) = %q, want %q", tt.properties, got, tt.want)
			}
		})
	}
}

// TestFormatValue verifies Cypher value formatting.
func TestFormatValue(t *testing.T) {
	tests := []struct {
		name  string
		value interface{}
		want  string
	}{
		{"string", "hello", "'hello'"},
		{"string with quote", "it's", "'it\\'s'"},
		{"int", 42, "42"},
		{"int64", int64(100), "100"},
		{"float64", 3.14, "3.14"},
		{"bool true", true, "true"},
		{"bool false", false, "false"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatValue(tt.value)
			if got != tt.want {
				t.Errorf("formatValue(%v) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

// TestQuoteIdent verifies identifier quoting.
func TestQuoteIdent(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"simple", `"simple"`},
		{"with space", `"with space"`},
		{"with\"quote", `"with""quote"`},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := quoteIdent(tt.input); got != tt.want {
				t.Errorf("quoteIdent(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestNewGraphDB verifies that a graph DB handle can be created.
func TestNewGraphDB(t *testing.T) {
	// This is a smoke test that the package compiles and basic types work.
	// Integration tests require a live Apache AGE instance.
	db := bun.NewDB(nil, pgdialect.New())
	if db == nil {
		t.Fatal("bun.NewDB returned nil")
	}
}

// TestContext verifies context is passed through (compile-time check).
func TestContext(t *testing.T) {
	// Verify context.Context is used in function signatures
	var _ func(context.Context, *bun.DB, string) error = CreateGraph
	var _ func(context.Context, *bun.DB, string) error = DropGraph
	var _ func(context.Context, *bun.DB, string) error = EnsureSchema
	var _ func(context.Context, *bun.DB, string, string, map[string]interface{}) error = InsertVertex
	var _ func(context.Context, *bun.DB, string, string, string, string, string, map[string]interface{}) error = InsertEdge
}
