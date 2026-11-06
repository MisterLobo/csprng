package models

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Orgs is tenant.orgs — the tenant-local org carrier for ADR-038a D7–D9
// (TKT-317). One row per schema participation: in the org's own tenant
// schema the row carries tenant_id = uuid.Nil (org-as-tenant identity),
// in every other participating tenancy's schema the row carries
// tenant_id = NULL (non-tenant org participation). No cross-schema
// resolution exists — the row lives where the participation lives.
//
//   - ID is TEXT: org ids are the established TEXT natural keys of the
//     tenant tables (providers.org_id, org_settings.org_id,
//     org_booking_policies.org_id), so the FK below is TEXT→TEXT.
//   - TenantID is *uuid.UUID, the repo's established nullable-UUID shape
//     (audit_bun.go AuditLog.ActorID / SessionID). The Go field is named
//     TenantID because that is the column the ticket pins; it is NOT the
//     schema-boundary tenant column rbac-rls.md §3.3 forbids — the
//     boundary for this table is still the schema (this row lives inside
//     one tenant schema), and tenant_id here is the ADR-038a sentinel
//     carrier. models_test.go's no-TenantID-column guard exempts Orgs
//     for exactly this reason (recorded in TKT-317's decision log).
//   - No kind column: ADR-038a rejected it; the sentinel plus the CHECK
//     carry the org-as-tenant vs non-tenant distinction.
type Orgs struct {
	bun.BaseModel `bun:"table:orgs"`

	ID        string     `bun:"id,pk,type:text"`
	TenantID  *uuid.UUID `bun:"tenant_id,nullzero,type:uuid"`
	CreatedAt time.Time  `bun:"created_at,notnull,default:now()"`
}

// OrgsSentinel is the uuid.Nil value that marks an org-as-tenant row
// (ADR-038a D8). It is a sentinel, never a real tenant id: it must never
// be used as a join key to public.tenants (see ResolveOrgTenantSchema).
const OrgsSentinel = "00000000-0000-0000-0000-000000000000"

// OrgsChecks is the single source for the sentinel CHECK on orgs
// (TKT-317), following the AvailabilityChecks pattern: consumed by the
// 000042 migration SQL (template shape) and by EnsureTenantSchema via
// tenantExtraChecks() (runtime per-tenant shape), pinned by parity
// tests on both sides. The CHECK is exhaustive over the mapping:
// NULL (non-tenant org participation) or uuid.Nil (org-as-tenant), and
// nothing else — any third UUID is rejected by the database.
var OrgsChecks = []TableCheck{
	{Table: "orgs", Name: "orgs_tenant_id_sentinel_chk", Expr: "tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000'"},
}

// TableForeignKey is a named FOREIGN KEY constraint Bun cannot render
// from struct tags (no ref option produces a schema-qualified,
// same-schema REFERENCES with ON DELETE). Name is the SQL constraint
// name (shared by the migration file and EnsureTenantSchema); Table is
// the unqualified source table; Columns/RefColumns are the parenthesised
// column lists; RefTable is the unqualified target table in the SAME
// schema; OnDelete is the referential action.
type TableForeignKey struct {
	Table      string
	Name       string
	Columns    string
	RefTable   string
	RefColumns string
	OnDelete   string
}

// OrgsForeignKeys is the single source for the providers→orgs FK
// (TKT-317): providers.org_id REFERENCES orgs(id) ON DELETE SET NULL,
// same-schema (tenant_{tid}). Deleting an org detaches its providers
// (org_id → NULL) instead of deleting them; the detach audit and status
// re-evaluation live in DeleteOrg (orgs_detach.go), never in a trigger.
var OrgsForeignKeys = []TableForeignKey{
	{Table: "providers", Name: "providers_org_id_fk", Columns: "(org_id)", RefTable: "orgs", RefColumns: "(id)", OnDelete: "SET NULL"},
}

// IsOrgAsTenant reports whether o is an org-as-tenant row — the ONLY
// rows allowed to carry the uuid.Nil sentinel (ADR-038a D8). A nil Org,
// or a nil TenantID (NULL = non-tenant org participation), is not an
// org-as-tenant.
func IsOrgAsTenant(o *Orgs) bool {
	return o != nil && o.TenantID != nil && *o.TenantID == uuid.Nil
}

// ResolveOrgTenantSchema resolves the tenant schema for an org row.
//
// DOOR RULE (TKT-317 AC10): a row carrying the uuid.Nil sentinel is
// REFUSED as a cross-tenant read — the sentinel is an in-schema identity
// marker, never a schema name and never a join key to public.tenants.
// A NULL tenant_id (non-tenant participation) resolves to the schema
// the caller already holds, so it needs no resolution and is refused
// too: this function exists to make the refusal executable, and any
// caller that needs a schema must already have it from the request
// scope. Every non-nil, non-sentinel value is impossible (the CHECK
// rejects it) and is refused fail-closed as well.
func ResolveOrgTenantSchema(o *Orgs) (string, error) {
	if o == nil {
		return "", fmt.Errorf("orgs: nil org row")
	}
	if o.TenantID == nil {
		return "", fmt.Errorf("orgs: non-tenant org %q carries no tenant identity to resolve", o.ID)
	}
	if *o.TenantID == uuid.Nil {
		return "", fmt.Errorf("orgs: org %q carries the uuid.Nil sentinel; refusing cross-tenant resolution (sentinel is not a join key to public.tenants)", o.ID)
	}
	return "", fmt.Errorf("orgs: org %q carries a non-sentinel tenant_id, which the orgs CHECK forbids", o.ID)
}
