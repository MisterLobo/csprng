package models

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/csprng/core/internal/feetypes"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate/sqlschema"
	"github.com/uptrace/bun/schema"
)

// TestFeeModelDDLParity is the TKT-316f regression guard for the canonical
// embedded fee model. It drives the exact Bun inspector path dev AutoMigrate
// uses (schema.NewTables(PublicModels()...) + BunModelInspector.Inspect,
// bun v1.2.18 migrate/auto.go:185-188) and asserts the embedded `embed:fee_`
// flattening yields EXACTLY the three landed public.tenants fee columns with
// their pinned shape: the two TEXT fields NOT NULL DEFAULT 'commission' /
// 'percent' (matching 000062's status/plan pattern) and fee_value a nullable
// BIGINT with no DB default (nullzero). No fee_fee_* duplication or renames.
func TestFeeModelDDLParity(t *testing.T) {
	ctx := context.Background()
	tables := schema.NewTables(pgdialect.New())
	tables.Register(PublicModels()...)
	state, err := sqlschema.NewBunModelInspector(tables, sqlschema.WithSchemaName("public")).Inspect(ctx)
	if err != nil {
		t.Fatalf("BunModelInspector.Inspect over PublicModels() failed: %v", err)
	}

	var tenants sqlschema.Table
	for _, tbl := range state.GetTables() {
		if tbl.GetSchema() == "public" && tbl.GetName() == "tenants" {
			tenants = tbl
			break
		}
	}
	if tenants == nil {
		t.Fatal("public.tenants missing from the model desired state")
	}

	got := map[string]sqlschema.Column{}
	for _, col := range tenants.GetColumns() {
		if strings.HasPrefix(col.GetName(), "fee_") {
			got[col.GetName()] = col
		}
	}
	type shape struct {
		typ, def string
		nullable bool
	}
	want := map[string]shape{
		"fee_application": {"TEXT", "commission", false},
		"fee_kind":        {"TEXT", "percent", false},
		"fee_value":       {"BIGINT", "", true},
	}
	for name, w := range want {
		col, ok := got[name]
		if !ok {
			t.Errorf("fee column %s missing (all fee columns: %v)", name, got)
			continue
		}
		if typ := strings.ToUpper(col.GetSQLType()); typ != w.typ {
			t.Errorf("fee column %s SQL type = %q, want %q", name, typ, w.typ)
		}
		if col.GetIsNullable() != w.nullable {
			t.Errorf("fee column %s nullable = %v, want %v", name, col.GetIsNullable(), w.nullable)
		}
		if d := col.GetDefaultValue(); d != w.def {
			t.Errorf("fee column %s default = %q, want %q", name, d, w.def)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected fee column %q (embed prefix duplicated?) — want exactly %v", name, want)
		}
	}

	// Subfield tags: parseable, pinned types, and the rulings' defaults.
	feeType := reflect.TypeOf(feetypes.FeeConfig{})
	for _, tc := range []struct {
		field, wantType, wantDefault string
		notnull, nullzero            bool
	}{
		{"Application", "type:text", "default:'commission'", true, false},
		{"Kind", "type:text", "default:'percent'", true, false},
		{"Value", "type:bigint", "", false, true},
	} {
		f, ok := feeType.FieldByName(tc.field)
		if !ok {
			t.Fatalf("FeeConfig.%s missing", tc.field)
		}
		tag := f.Tag.Get("bun")
		if strings.ContainsAny(tag, "()") {
			t.Errorf("FeeConfig.%s bun tag %q has parentheses (parseLen Atoi)", tc.field, tag)
		}
		if !strings.Contains(tag, tc.wantType) {
			t.Errorf("FeeConfig.%s bun tag %q missing %q", tc.field, tag, tc.wantType)
		}
		if strings.Contains(tag, "notnull") != tc.notnull {
			t.Errorf("FeeConfig.%s bun tag %q notnull mismatch (want %v)", tc.field, tag, tc.notnull)
		}
		if strings.Contains(tag, "nullzero") != tc.nullzero {
			t.Errorf("FeeConfig.%s bun tag %q nullzero mismatch (want %v)", tc.field, tag, tc.nullzero)
		}
		if tc.wantDefault != "" && !strings.Contains(tag, tc.wantDefault) {
			t.Errorf("FeeConfig.%s bun tag %q missing %q", tc.field, tag, tc.wantDefault)
		}
	}
}
