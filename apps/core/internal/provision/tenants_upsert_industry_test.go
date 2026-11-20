package provision

import (
	"strings"
	"testing"
)

// TestTenantsSubdomainUpsertSuppliesCanonicalIndustry guards the TKT-316z
// /complete runtime bug. On a 000044-migrated schema, public.tenants.industry
// is NOT NULL with NO default and carries tenants_industry_check admitting
// exactly eight canonical keys. The provisioner's raw INSERT previously
// omitted industry, so a standalone tenant-row create failed with SQLSTATE
// 23502 ("null value in column industry ... violates not-null constraint").
//
// updateTenantsSubdomain talks to pgx directly and is not injectable, so the
// INSERT lives in the package-level tenantsSubdomainUpsertSQL seam. This test
// parses that seam and fails if the INSERT drops industry again (4 params)
// or supplies a value outside the canonical CHECK vocabulary.
func TestTenantsSubdomainUpsertSuppliesCanonicalIndustry(t *testing.T) {
	sql := tenantsSubdomainUpsertSQL

	// (1) industry must be one of the inserted columns.
	const cols = "INSERT INTO tenants (subdomain, slug, name, schema_name, industry)"
	if !strings.Contains(sql, cols) {
		t.Fatalf("upsert INSERT columns missing %q; got:\n%s", cols, sql)
	}

	// (2) the VALUES tuple must supply a fifth slot for industry. The
	// pre-fix four-slot shape is exactly what produced the 23502.
	const valuesPrefix = "VALUES ("
	at := strings.Index(sql, valuesPrefix)
	if at < 0 {
		t.Fatalf("upsert has no VALUES clause; got:\n%s", sql)
	}
	rest := sql[at+len(valuesPrefix):]
	end := strings.Index(rest, ")")
	if end < 0 {
		t.Fatalf("upsert VALUES tuple is unterminated; got:\n%s", sql)
	}
	params := strings.Split(rest[:end], ",")
	if len(params) != 5 {
		t.Fatalf("upsert VALUES has %d params, want 5 (industry must be supplied); got:\n%s", len(params), sql)
	}

	// (3) the supplied industry must be the canonical 'general' fallback
	// 000044 applies to unmappable values — and must satisfy its CHECK.
	industry := strings.TrimSpace(params[4])
	if industry != "'general'" {
		t.Errorf("upsert industry value = %s, want 'general'; got:\n%s", industry, sql)
	}
	// 000044_tenant_industry_controlled.up.sql:56-58 admits exactly these.
	canonical := map[string]bool{
		"general": true, "tutoring": true, "coaching": true, "consulting": true,
		"recruiting": true, "healthcare": true, "legal": true, "counselling": true,
	}
	if !canonical[strings.Trim(industry, "'")] {
		t.Errorf("upsert industry %s is outside the 000044 CHECK vocabulary; got:\n%s", industry, sql)
	}
}
