package s5campaign

import (
	"strings"

	"github.com/google/uuid"
)

// Every SQL string the campaign issues lives here, and nowhere else.
//
// That locality is load-bearing, not stylistic. AC-2's pass bar is a
// real gate over "roster reads stay tenant-local", and the strongest
// form of that gate is a static one over this file plus the
// s5campaignNoCrossTenantQueries test, which walks the package's SQL
// constants and refuses any query that could answer "which tenancies
// does this human hold". Scattering SQL through the driver would make
// that audit a grep across the package instead of a review of one
// file, and the gate would degrade into a comment.
//
// Rules every constant below obeys:
//
//   - Named columns only (house rule: never SELECT *).
//   - public-schema qualified, so no query depends on ambient
//     search_path.
//   - Every public.memberships read runs INSIDE a transaction pinned
//     with SET LOCAL app.current_tenant to exactly one tenancy (000011
//     gives the table strict isolation and no operator bypass, so a
//     scopeless read is both forbidden and vacuous).
//   - No LIKE sweep and no discovery query over the shared tables: the
//     campaign's inventory is named by the order (TKT-218b's rule —
//     "a discovery read IS the correlator").
//   - No query groups across tenancies, and none can: the cross-tenant
//     census is assembled from PER-SCOPE samples by joining their results
//     in Go (ScopedCensusReader.Census), because a union computed inside
//     one statement is still one scope. The remaining census probes are
//     the ticket's own, run inside one scope.

// rosterSQL reads ONE tenancy's roster. Pinned by scope, so it cannot
// see — and therefore cannot leak — another tenancy's rows. The
// revoked filter matches the repository's canonical active-membership
// rule (authz.MembershipRepository.GetMemberships).
const rosterSQL = `SELECT user_id, role FROM public.memberships WHERE revoked_at IS NULL`

// MembershipsForAnchorSQL reads one anchor's grants INSIDE one scope.
// It is the post-confirmation retire read: the plan names the scopes,
// never this read, so it discovers nothing.
const membershipsForAnchorSQL = `SELECT count(*) FROM public.memberships WHERE user_id = ?`

// DeleteMembershipsForAnchorSQL retires one anchor's legacy C-side
// grant rows under the swept scope. Plan-named anchors and plan-named
// scopes only — the campaign never sweeps by LIKE and never issues this
// without a SET LOCAL for the scope it is deleting in.
const deleteMembershipsForAnchorSQL = `DELETE FROM public.memberships WHERE user_id = ?`

// --- the closing census ---------------------------------------------

// CensusAnchorTenantsSQL samples, INSIDE ONE SCOPE, the tenant ids that
// hold grants for the campaign's NAMED anchors. It is the constituent of
// the cross-tenant measurement: one row per (anchor, tenant) pair visible
// in this scope, and the union across scopes happens in the CALLER,
// because a union computed inside one statement is still one scope — which
// is precisely the shape the AC-6 vacuity took.
//
// The IN list is closed by censusAnchorList, which renders the plan's
// anchor ids — typed UUIDs, never raw input — so the statement names the
// population instead of reading the whole shared table: a discovery read
// across tenancies IS the correlator TKT-218b ruled is the thing this
// migration exists to destroy. Under 000011 every row it can see carries
// the scope's own tenant_id, which the reader asserts and refuses on — the
// engine pins the read, and the assertion makes that pin observable rather
// than assumed (the M7 lesson).
const censusAnchorTenantsSQL = `SELECT user_id, tenant_id FROM public.memberships WHERE user_id IN (`

// CensusSharedSubsSQL is AC-6's second probe in shape, scoped.
//
// The tenant filter is load-bearing, not decoration. 000011 gives
// public.opaque_records an is_b1_admin BYPASS, so on the campaign's
// operator handle a SET LOCAL scope changes nothing for this table: an
// unscoped count is a VENUE-WIDE count wearing a scope, it reads whatever
// any other lane's fixture happens to hold, and it makes a cut tenancy's
// record carry numbers about tenancies it never touched. Naming the
// record's own tenancy is what makes the field mean what the record format
// says it means ("all four census ints run SCOPED to this one tenant").
const censusSharedSubsSQL = `SELECT count(*) FROM (SELECT sub FROM public.opaque_records WHERE tenant_id = ? GROUP BY sub HAVING count(*) > 1) shared_subs`

// CensusVaultV1SQL is AC-6's third probe in shape, scoped the same way.
const censusVaultV1SQL = `SELECT count(*) FROM public.opaque_records WHERE sub LIKE 'vault:v1:%' AND tenant_id = ?`

// CensusTenantBoundUserIDsSQL is the P5 erasure-hold probe, scoped the same
// way. It counts rows in THIS tenancy whose user_id survived 000027 —
// never re-erased by the campaign.
const censusTenantBoundUserIDsSQL = `SELECT count(*) FROM public.opaque_records WHERE tenant_id = ? AND user_id IS NOT NULL`

// --- the machine phase ----------------------------------------------

// The machine phase is the procedure's own job: s5split.Run takes
// VaultPurgeSubs, SeedDoubleSubs and SeedDoubleUserIDs as plan input
// and deletes them. The campaign supplies no machine SQL at all, which
// is why this package holds no DELETE against public.opaque_records —
// the only writer of the shared verifier table is the procedure.

// TenantStatusSQL reads one tenancy's frozen journey status. The
// directory serves the same fact through its id-keyed door; this
// constant exists only for the AC-2 static gate's completeness (every
// SQL the package issues is listed in this file).
const tenantStatusSQL = `SELECT status FROM public.tenants WHERE id = ?`

// setScopeSQL pins the transaction's tenant scope. It MUST run inside
// a transaction: SET LOCAL has no effect outside one, so a scopeless
// call would silently widen back to the handle default. The id is a
// typed UUID rendered by String — never raw input — so interpolation
// is safe.
const setScopeSQL = `SET LOCAL app.current_tenant = '`

// auditInsertOnceSQL is the campaign's tenant-local audit entry,
// exactly-once on (action, resource_id) — the same emit-first
// discipline the procedure uses, so a crash between audit and delete
// converges on re-run instead of leaving rows gone with no entry.
const auditInsertOnceSQL = `INSERT INTO audit_log (id, occurred_at, version, action, actor_type, actor_id, resource_type, resource_id, outcome, metadata, signature, signer_kid) SELECT ?, ?, '1', ?, ?, ?, ?, ?, 'success', ?::jsonb, ?, ? WHERE NOT EXISTS (SELECT 1 FROM audit_log WHERE action = ? AND resource_id = ?)`

// censusAnchorList renders a census sample's anchor IN list and closes it.
// It is the same discipline as setScopeSQL below: typed UUIDs rendered by
// String, never raw input, so interpolation cannot be steered.
func censusAnchorList(anchors []uuid.UUID) string {
	quoted := make([]string, 0, len(anchors))
	for _, a := range anchors {
		quoted = append(quoted, "'"+a.String()+"'")
	}
	return strings.Join(quoted, ",") + ")"
}

// currentScopeSQL reads the transaction's pinned tenant scope back out.
// The census reader uses it to PROVE its own SET LOCAL took effect rather
// than assuming it: on the campaign's operator handle the opaque_records
// probes carry the operator bypass (000011), so a scope change is
// invisible to them, and the memberships probe is structurally zero under
// any scope — which is exactly why the F4/F5 vacuous shape would
// otherwise be undetectable here.
const currentScopeSQL = `SELECT current_setting('app.current_tenant')`

// normalizeJSONBSQL reads the engine's own normalization of the audit
// metadata document back out, so the signed bytes are the STORED bytes
// (jsonb reorders keys and spacing; signing our own spelling would
// leave the entry unverifiable).
const normalizeJSONBSQL = `SELECT (?::jsonb)::text`
