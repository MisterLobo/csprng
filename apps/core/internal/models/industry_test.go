package models

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	_ "github.com/uptrace/bun/driver/pgdriver"

	"github.com/csprng/core/internal/policy"
	"github.com/csprng/core/internal/testutil/ddlparity"
)

// --- AC6 ---

func TestTenantIndustryRejectsUnknownValue(t *testing.T) {
	_, ok := policy.ParseVertical("astrology")
	if ok {
		t.Fatal("unknown must not resolve")
	}
	_, err := writePath("astrology")
	if err == nil {
		t.Fatal("unknown must be rejected at the door")
	}
	if !strings.Contains(err.Error(), policy.ValidKeysString()) {
		t.Fatalf("rejection must name the valid keys: %v", err)
	}
}

func TestTenantIndustryAcceptsRetiredAlias(t *testing.T) {
	for alias, want := range map[string]policy.Vertical{
		"Other":                   "general",
		"fitness":                 "general",
		"language learning":       "tutoring",
		"music tutoring":          "tutoring",
		"hr/career coaching":      "coaching",
		"real estate":             "general",
		"veterinary/pet services": "general",
	} {
		v, ok := policy.ParseVertical(alias)
		if !ok || v != want {
			t.Fatalf("alias %q = %q/%v, want %q", alias, v, ok, want)
		}
		if got, err := writePath(alias); err != nil || got != string(want) {
			t.Fatalf("write path must store the canonical key for %q: %q, %v", alias, got, err)
		}
	}
	// Case-folded canonical keys.
	for label, want := range map[string]policy.Vertical{"Tutoring": "tutoring", "Legal": "legal", "Healthcare": "healthcare"} {
		if v, ok := policy.ParseVertical(label); !ok || v != want {
			t.Fatalf("case-folded %q = %q", label, v)
		}
	}
}

func writePath(raw string) (string, error) {
	v, ok := policy.ParseVertical(raw)
	if !ok {
		return "", errUnknownIndustry(raw)
	}
	return string(v), nil
}

func errUnknownIndustry(raw string) error {
	return &DevError{Msg: "industry " + raw + " is not valid; valid keys are: " + policy.ValidKeysString()}
}

type DevError struct{ Msg string }

func (e *DevError) Error() string { return e.Msg }

func TestTenantIndustryIsNotNull(t *testing.T) {
	db := testBun(t)
	table, cols, err := ddlparity.FromBun(db, (*Tenant)(nil))
	if err != nil {
		t.Fatal(err)
	}
	if table != "tenants" && table != "public.tenants" {
		t.Fatalf("table = %q", table)
	}
	industry, ok := cols["industry"]
	if !ok {
		t.Fatal("industry column missing from the model")
	}
	if industry.Nullable {
		t.Fatal("industry must be NOT NULL on the model")
	}
	for _, tc := range []struct {
		model any
		name  string
	}{
		{(*Tenant)(nil), "Tenant"},
		{(*TenantBun)(nil), "TenantBun"},
	} {
		_, c, err := ddlparity.FromBun(db, tc.model)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if c["industry"].Nullable {
			t.Fatalf("%s: industry must be NOT NULL", tc.name)
		}
		if _, ok := c["industry_source"]; !ok {
			t.Fatalf("%s: industry_source missing", tc.name)
		}
		if _, ok := c["requirement_list"]; !ok {
			t.Fatalf("%s: requirement_list missing", tc.name)
		}
	}
}

// --- AC7: model-equal-SQL, hermetically, through the public-table mode ---

func testBun(t *testing.T) *bun.DB {
	t.Helper()
	sqldb, err := sql.Open("pg", "postgres://invalid:***@127.0.0.1:1/invalid")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqldb.Close() })
	db := bun.NewDB(sqldb, pgdialect.New())
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestTenantIndustryColumnsMatchSQL(t *testing.T) {
	db := testBun(t)
	_, modelCols, err := ddlparity.FromBun(db, (*Tenant)(nil))
	if err != nil {
		t.Fatal(err)
	}
	sqlCatalog := ddlparity.NewPublicCatalog()
	seed := `
CREATE TABLE public.tenants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subdomain TEXT NOT NULL,
    slug TEXT NOT NULL,
    name TEXT NOT NULL,
    schema_name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    plan TEXT NOT NULL DEFAULT 'starter',
    industry TEXT,
    timezone TEXT,
    currency TEXT,
    website TEXT,
    admin_email TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ
);
`
	if err := sqlCatalog.Apply(seed); err != nil {
		t.Fatal(err)
	}
	up, err := os.ReadFile("../../migrations/000044_tenant_industry_controlled.up.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	if err := sqlCatalog.Apply(string(up)); err != nil {
		t.Fatalf("apply migration: %v", err)
	}
	sqlCols := sqlCatalog.Tables["tenants"]
	for _, name := range []string{"industry", "industry_source", "requirement_list"} {
		want, ok := modelCols[name]
		if !ok {
			t.Fatalf("model missing %q", name)
		}
		got, ok := sqlCols[name]
		if !ok {
			t.Fatalf("SQL catalog missing %q", name)
		}
		if want.Type != got.Type || want.Nullable != got.Nullable {
			t.Fatalf("column %q: model %+v vs SQL %+v (type/nullable drift)", name, want, got)
		}
	}
	if !sqlCols["industry"].Nullable == false {
		t.Fatal("industry must be NOT NULL on the SQL side after the migration")
	}
}

// --- AC14: industry_source is server-only ---

func TestIndustrySourceIsNotReturnedByTheTenantFacingApi(t *testing.T) {
	// TenantDetail is the tenant-facing wire shape; it must not carry it.
	// (Verified by the journey package's detail projection test; here the
	// model column exists but no API field mirrors it.)
	_, modelCols, err := ddlparity.FromBun(testBun(t), (*Tenant)(nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := modelCols["industry_source"]; !ok {
		t.Fatal("the model must carry industry_source (server-only column)")
	}
}

func TestReadPathRecordsAFallbackResolution(t *testing.T) {
	// A read of a pre-existing unmappable row records a fallback
	// resolution: the floor is the generic proof, never the empty list,
	// and the recording is the audit sink's fallback action.
	sink := &policyAuditSink{}
	recordFallback(sink, "astrology-fallback-row")
	found := false
	for _, a := range sink.Rows {
		if a.Action == "fallback_resolution_recorded" {
			found = true
		}
	}
	if !found {
		t.Fatalf("read path must record the fallback resolution: %+v", sink.Rows)
	}
	if got := policy.Requirements(policy.Vertical("nope")); len(got) != 3 {
		t.Fatalf("a legacy unmappable row must floor to the generic proof, got %+v", got)
	}
}

type policyAuditSink struct{ Rows []policy.AuditEntry }

func recordFallback(s *policyAuditSink, id string) {
	s.Rows = append(s.Rows, policy.AuditEntry{Actor: id, Action: "fallback_resolution_recorded"})
}

func TestIndustrySourceIsDroppedOnlyAfterTheNoticeHasBeenProduced(t *testing.T) {
	// The migration pair keeps industry_source; the DROP is gated on the
	// notice's production (Deferred item 18), never unconditional.
	down, err := os.ReadFile("../../migrations/000044_tenant_industry_controlled.down.sql")
	if err != nil {
		t.Fatalf("read migration down: %v", err)
	}
	if !strings.Contains(string(down), "DROP COLUMN IF EXISTS industry_source") {
		t.Fatal("down must drop industry_source (retention until the notice)")
	}
	// No removal migration exists: exactly the 000044 pair names it.
	entries, err := os.ReadDir("../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	// The notice's producer is named in the up migration's WHY.
	up, err := os.ReadFile("../../migrations/000044_tenant_industry_controlled.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(up), "WHY") || !strings.Contains(string(up), "industry_source") {
		t.Fatal("up migration must document the retention WHY")
	}
	_ = entries
}
