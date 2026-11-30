package models

import (
	"os"
	"testing"

	"github.com/csprng/core/internal/testutil/ddlparity"
)

// TKT-316z — the persisted tenant-class carrier (R11). The model is the
// Go-first source of truth; the generated migration 000060 must agree with
// it on the single column this slice adds. F-DISPATCH-2 pins the column as
// nullable with no CHECK and no NOT NULL — the lane-scoped admit-time bind
// is the only presence gate.

func TestTenantClassModelShape(t *testing.T) {
	db := testBun(t)
	for _, tc := range []struct {
		model any
		name  string
	}{
		{(*Tenant)(nil), "Tenant"},
		{(*TenantBun)(nil), "TenantBun"},
	} {
		_, cols, err := ddlparity.FromBun(db, tc.model)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		class, ok := cols["class"]
		if !ok {
			t.Fatalf("%s: class column missing from the model", tc.name)
		}
		if class.Type != "smallint" {
			t.Fatalf("%s: class type = %q, want smallint", tc.name, class.Type)
		}
		if !class.Nullable {
			t.Fatalf("%s: class must be nullable (no NOT NULL gate, F-DISPATCH-2)", tc.name)
		}
		if class.Default != "" {
			t.Fatalf("%s: class must carry no default (never a default, R11)", tc.name)
		}
		if class.PrimaryKey {
			t.Fatalf("%s: class must not be a primary key", tc.name)
		}
	}
}

func TestTenantClassMatchesGeneratedSQL(t *testing.T) {
	db := testBun(t)
	_, modelCols, err := ddlparity.FromBun(db, (*Tenant)(nil))
	if err != nil {
		t.Fatal(err)
	}
	want, ok := modelCols["class"]
	if !ok {
		t.Fatal("model missing class")
	}

	sqlCatalog := ddlparity.NewPublicCatalog()
	// Chain state before 000060: public.tenants without the class column.
	seed := `
CREATE TABLE public.tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subdomain TEXT NOT NULL,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    schema_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    plan TEXT NOT NULL DEFAULT 'starter',
    industry TEXT NOT NULL,
    industry_source TEXT,
    requirement_list TEXT,
    admin_email TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
`
	if err := sqlCatalog.Apply(seed); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../../migrations/000060_tenant_class.up.sql")
	if err != nil {
		t.Fatalf("read up migration: %v", err)
	}
	if err := sqlCatalog.Apply(string(up)); err != nil {
		t.Fatalf("apply up migration: %v", err)
	}
	got, ok := sqlCatalog.Tables["tenants"]["class"]
	if !ok {
		t.Fatal("SQL catalog missing class after 000060")
	}
	if want.Type != got.Type || want.Nullable != got.Nullable || want.Default != got.Default {
		t.Fatalf("class column drift: model %+v vs SQL %+v", want, got)
	}
	if got.Type != "smallint" || !got.Nullable || got.Default != "" {
		t.Fatalf("class must be nullable smallint with no default: %+v", got)
	}

	// The generated down direction removes exactly the column.
	down, err := os.ReadFile("../../migrations/000060_tenant_class.down.sql")
	if err != nil {
		t.Fatalf("read down migration: %v", err)
	}
	if err := sqlCatalog.Apply(string(down)); err != nil {
		t.Fatalf("apply down migration: %v", err)
	}
	if _, ok := sqlCatalog.Tables["tenants"]["class"]; ok {
		t.Fatal("000060 down must drop the class column")
	}
}
