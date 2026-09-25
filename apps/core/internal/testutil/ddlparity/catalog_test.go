package ddlparity

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	_ "github.com/uptrace/bun/driver/pgdriver"
)

type bunFixture struct {
	bun.BaseModel `bun:"table:fixtures"`

	ID         string  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	NaturalKey string  `bun:"natural_key,notnull,type:text,default:'seed'"`
	Optional   *string `bun:"optional,nullzero,type:text"`
}

func TestCatalogAppliesOrderedCreateAndAlter(t *testing.T) {
	catalog := NewCatalog()
	err := catalog.Apply(`
-- ignored comments and public DDL
CREATE TABLE IF NOT EXISTS public.platform_rows (id TEXT);
CREATE TABLE IF NOT EXISTS public.tenant_template.fixtures (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    natural_key TEXT NOT NULL DEFAULT 'seed'::text,
    amount INTEGER,
    parent_id UUID,
    CONSTRAINT fixture_parent_fk FOREIGN KEY (parent_id) REFERENCES public.tenant_template.parents(id)
);
CREATE INDEX ignored ON public.tenant_template.fixtures (natural_key);
ALTER TABLE public.tenant_template.fixtures ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE public.tenant_template.fixtures ALTER COLUMN amount TYPE BIGINT USING amount::bigint;
ALTER TABLE public.tenant_template.fixtures ALTER COLUMN amount SET DEFAULT 0;
ALTER TABLE public.tenant_template.fixtures ALTER COLUMN parent_id SET NOT NULL;
`)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := catalog.Tables["platform_rows"]; exists {
		t.Fatal("public table leaked into tenant catalog")
	}
	columns := catalog.Tables["fixtures"]
	if got := columns["id"]; got.Type != "uuid" || got.Nullable || !got.PrimaryKey || got.Default != "gen_random_uuid()" {
		t.Fatalf("id contract = %+v", got)
	}
	if got := columns["natural_key"]; got.Type != "text" || got.Nullable || got.Default != "'seed'" {
		t.Fatalf("natural_key contract = %+v", got)
	}
	if got := columns["amount"]; got.Type != "bigint" || got.Default != "0" {
		t.Fatalf("amount contract = %+v", got)
	}
	if got := columns["parent_id"]; got.Type != "uuid" || got.Nullable {
		t.Fatalf("parent_id contract = %+v", got)
	}
	if got := columns["enabled"]; got.Type != "boolean" || got.Nullable || got.Default != "true" {
		t.Fatalf("enabled contract = %+v", got)
	}
	if len(catalog.ForeignKeys["fixtures"]) != 1 {
		t.Fatalf("foreign keys = %+v", catalog.ForeignKeys)
	}
}

func TestCatalogAppliesPrimaryKeyConstraint(t *testing.T) {
	catalog := NewCatalog()
	if err := catalog.Apply(`
CREATE TABLE tenant_template.pairs (left_id UUID NOT NULL, right_id UUID NOT NULL);
ALTER TABLE tenant_template.pairs ADD CONSTRAINT pairs_pk PRIMARY KEY (left_id, right_id);
`); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"left_id", "right_id"} {
		if !catalog.Tables["pairs"][column].PrimaryKey || catalog.Tables["pairs"][column].Nullable {
			t.Fatalf("%s did not inherit primary-key contract", column)
		}
	}
}

func TestFromBunAndCompare(t *testing.T) {
	sqldb, err := sql.Open("pg", "postgres://invalid:invalid@127.0.0.1:1/invalid")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	table, columns, err := FromBun(db, (*bunFixture)(nil))
	if err != nil {
		t.Fatal(err)
	}
	model := NewCatalog()
	model.Tables[table] = columns

	sqlCatalog := NewCatalog()
	if err := sqlCatalog.Apply(`
CREATE TABLE tenant_template.fixtures (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  natural_key TEXT NOT NULL DEFAULT 'seed',
  optional TEXT,
  extra INTEGER
);
`); err != nil {
		t.Fatal(err)
	}
	differences := Compare(model, sqlCatalog)
	if len(differences) != 1 || differences[0].Location != "fixtures.extra" {
		t.Fatalf("differences = %+v", differences)
	}

	sqlCatalog.Tables["fixtures"]["natural_key"] = Column{Type: "uuid", Default: "'seed'"}
	differences = Compare(model, sqlCatalog)
	if len(differences) != 2 {
		t.Fatalf("type/default differences = %+v", differences)
	}
	foundNaturalKey := false
	for _, difference := range differences {
		if strings.Contains(difference.Error(), "fixtures.natural_key") {
			foundNaturalKey = true
		}
	}
	if !foundNaturalKey {
		t.Fatalf("natural-key drift missing: %+v", differences)
	}
}

func TestCompareDetectsForeignKeyTypeAndMissingTable(t *testing.T) {
	model := NewCatalog()
	model.Tables["children"] = map[string]Column{"parent_id": {Type: "uuid", Nullable: false}}
	sqlCatalog := NewCatalog()
	sqlCatalog.Tables["children"] = map[string]Column{"parent_id": {Type: "uuid", Nullable: false}}
	sqlCatalog.Tables["parents"] = map[string]Column{"id": {Type: "text", Nullable: false}}
	sqlCatalog.ForeignKeys["children"] = []ForeignKey{{Name: "children_parent_fk", Columns: []string{"parent_id"}, TargetTable: "parents", TargetColumns: []string{"id"}}}

	differences := Compare(model, sqlCatalog)
	if len(differences) != 3 {
		t.Fatalf("differences = %+v", differences)
	}
	joined := differences[0].Error() + differences[1].Error() + differences[2].Error()
	for _, want := range []string{"parents", "children.foreign_keys", "children.parent_id.fk_type"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("differences %q missing %q", joined, want)
		}
	}
}

func TestNormalizersAndStatementValidation(t *testing.T) {
	if NormalizeType("TIMESTAMP WITH TIME ZONE") != "timestamptz" || NormalizeType("BOOL") != "boolean" {
		t.Fatal("type normalization")
	}
	if NormalizeDefault("'[]'::JSONB") != "'[]'" || NormalizeDefault("CURRENT_TIMESTAMP") != "now()" {
		t.Fatal("default normalization")
	}
	if _, err := splitStatements("SELECT ';'"); err != nil {
		t.Fatalf("quoted semicolon: %v", err)
	}
	if _, err := splitStatements("SELECT 'unterminated"); err == nil {
		t.Fatal("unterminated quote accepted")
	}
}
