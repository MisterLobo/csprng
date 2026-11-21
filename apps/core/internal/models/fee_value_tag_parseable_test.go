package models

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/migrate/sqlschema"
	"github.com/uptrace/bun/schema"
)

// TestFeeValueTagBunParseable is the TKT-316f dev-boot-warning regression
// guard. Bun v1.2.18 (and v1.3.0) sqlschema.parseLen Atoi's everything between
// a model field's CreateTableSQLType parentheses; a `type:numeric(11,2)` tag
// therefore makes BunModelInspector.Inspect (the exact path dev AutoMigrate
// drives over PublicModels()) fail with
//
//	parse length in "numeric(11,2)": strconv.Atoi: parsing "11,2": invalid syntax
//
// The authoritative column shape stays numeric(11,2) in 000062 up.sql; the
// model tag relaxes to `numeric` (no parentheses) because the pgdialect DB
// inspector reports a numeric(11,2) column as data_type=numeric with
// character_maximum_length NULL (VarcharLen 0), so CompareType sees the model
// and DB as equal and emits no precision-shifting ALTER. See the TKT-316f
// decision log row dated 2026-11-22.
func TestFeeValueTagBunParseable(t *testing.T) {
	ctx := context.Background()

	// 1) Drive the real Bun inspector path dev AutoMigrate uses: the same
	// schema.NewTables(PublicModels()...) + BunModelInspector.Inspect that
	// migrate.NewAutoMigrator wires in (bun v1.2.18 migrate/auto.go:185-188).
	tables := schema.NewTables(pgdialect.New())
	tables.Register(PublicModels()...)
	state, err := sqlschema.NewBunModelInspector(tables, sqlschema.WithSchemaName("public")).Inspect(ctx)
	if err != nil {
		t.Fatalf("BunModelInspector.Inspect over PublicModels() failed: %v "+
			"(a fee_value tag Bun cannot parse breaks every dev boot with CSPRNG_AUTO_MIGRATE=1)", err)
	}

	var found bool
	for _, tbl := range state.GetTables() {
		if tbl.GetSchema() != "public" || tbl.GetName() != "tenants" {
			continue
		}
		for _, col := range tbl.GetColumns() {
			if col.GetName() != "fee_value" {
				continue
			}
			found = true
			if got := strings.ToUpper(col.GetSQLType()); got != "NUMERIC" {
				t.Errorf("fee_value desired SQL type = %q, want NUMERIC", got)
			}
			if got := col.GetVarcharLen(); got != 0 {
				t.Errorf("fee_value VarcharLen = %d, want 0: a parenthesized length makes "+
					"the diff engine try to ALTER the authoritative numeric(11,2) column", got)
			}
		}
	}
	if !found {
		t.Fatal("public.tenants.fee_value missing from the model desired state")
	}

	// 2) Assert both parallel model tags directly so a future edit that
	// reintroduces a comma in parentheses is caught even if one model ever
	// leaves PublicModels().
	for _, m := range []struct {
		name string
		typ  reflect.Type
	}{
		{"Tenant", reflect.TypeOf(Tenant{})},
		{"TenantBun", reflect.TypeOf(TenantBun{})},
	} {
		f, ok := m.typ.FieldByName("FeeValue")
		if !ok {
			t.Fatalf("%s.FeeValue field missing", m.name)
		}
		tag := f.Tag.Get("bun")
		if strings.ContainsAny(tag, "()") {
			t.Errorf("%s.FeeValue bun tag %q has parentheses: sqlschema.parseLen Atoi's "+
				"their contents and rejects a comma (bun v1.2.18/v1.3.0)", m.name, tag)
		}
		if !strings.Contains(tag, "type:numeric") {
			t.Errorf("%s.FeeValue bun tag %q must keep an explicit numeric type override "+
				"so the desired state stays compatible with numeric(11,2)", m.name, tag)
		}
	}
}
