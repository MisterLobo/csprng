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
// bun v1.2.18 migrate/auto.go:185-188) and asserts that the `bun:"embed:fee_"`
// flattening produces EXACTLY the three landed public.tenants fee columns —
// no fee_fee_* duplication, no renamed/dropped column. It also asserts the
// subfield tags are parseable (no parenthesized length: sqlschema.parseLen
// Atoi's the contents and rejects a comma) and carry the pinned types.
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

	got := map[string]string{}
	for _, col := range tenants.GetColumns() {
		name := col.GetName()
		if strings.HasPrefix(name, "fee_") {
			got[name] = strings.ToUpper(col.GetSQLType())
		}
	}
	want := map[string]string{
		"fee_application": "TEXT",
		"fee_kind":        "TEXT",
		"fee_value":       "BIGINT",
	}
	for name, typ := range want {
		if got[name] != typ {
			t.Errorf("fee column %s SQL type = %q, want %q (all fee columns: %v)", name, got[name], typ, got)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected fee column %q (embed prefix duplicated?) — want exactly %v", name, want)
		}
	}

	// Subfield tags: parseable and pinned; no DB DEFAULT / NOT NULL.
	feeType := reflect.TypeOf(feetypes.FeeConfig{})
	for _, tc := range []struct{ field, wantType string }{
		{"Application", "type:text"},
		{"Kind", "type:text"},
		{"Value", "type:bigint"},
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
		if strings.Contains(tag, "default:") || strings.Contains(tag, "notnull") {
			t.Errorf("FeeConfig.%s bun tag %q must not carry DB default/NOT NULL", tc.field, tag)
		}
	}
}
