package authz

import "fmt"

// Role is a typed enumeration of the seven RBAC roles defined in
// docs/architecture/rbac-rls.md §2.1. Roles are deliberately string-
// typed at the JWT-claim surface (Phase 1 OPAQUE-first JWT carries a
// roles array of strings per docs/architecture/auth.md), but the
// application boundary uses the typed Role value to make every
// permission check an exhaustive compile-time check rather than a
// stringly-typed one. Conversion between the two is handled by the
// ParseRole helper.
type Role string

const (
	// RoleB1PlatformAdmin — B1 platform owner, manages tenants, views
	// platform metrics, manages global settings (§2.1). Operates on the
	// `public` schema; tenant_id MAY be absent in claims for B1
	// platform operations (§2.3 + this package's B1-tenant rule).
	RoleB1PlatformAdmin Role = "b1.platform_admin"

	// RoleOrgAdmin — B2 org admin, manages org settings, users,
	// billing (§2.1).
	RoleOrgAdmin Role = "b2.org_admin"

	// RoleOrgMember — B2 org member, uses the platform within the org
	// (§2.1).
	RoleOrgMember Role = "b2.org_member"

	// RoleOrgViewer — B2 org viewer, read-only access (§2.1).
	RoleOrgViewer Role = "b2.org_viewer"

	// RoleProvider — C service provider, offers services, manages
	// availability, views bookings (§2.1).
	RoleProvider Role = "c.provider"

	// RoleConsumer — C service consumer, books services, manages own
	// bookings (§2.1).
	RoleConsumer Role = "c.consumer"

	// RoleIndependent — self-onboarded provider, equivalent to
	// Provider but without an org (§2.1). Lives in a separate schema
	// `ind_{provider_id}` per §6 + §3.4.
	RoleIndependent Role = "c.independent"
)

// AllRoles returns every defined Role. The slice is the source of
// truth for exhaustive loops in tests and admin tooling; do not
// modify the returned slice.
func AllRoles() []Role {
	return []Role{
		RoleB1PlatformAdmin,
		RoleOrgAdmin,
		RoleOrgMember,
		RoleOrgViewer,
		RoleProvider,
		RoleConsumer,
		RoleIndependent,
	}
}

// IsB1Platform reports whether the role operates on the B1 platform
// boundary (i.e. it MAY be used without a tenant_id in the JWT per
// §2.3 Phase 1). At the time of writing only RoleB1PlatformAdmin is
// a B1 role. The function exists so future B1-platform roles can be
// added without touching every caller.
func (r Role) IsB1Platform() bool {
	return r == RoleB1PlatformAdmin
}

// IsProviderSide reports whether the role is a C-side provider-party
// grant — `c.provider` or `c.independent` (§2.1). TKT-125o uses it as
// the party signal on the FetchWrappedKeys surface: the caller's leg is
// read from the forwarded JWT `roles[]` claim, never from a request
// field, and a provider-side grant WINS for a caller holding both.
func (r Role) IsProviderSide() bool {
	return r == RoleProvider || r == RoleIndependent
}

// IsValid reports whether r is one of the defined roles. Unknown
// roles resolve to deny by default in the permission matrix, but
// callers can use IsValid to short-circuit earlier (e.g. to return a
// typed error rather than the generic "role not in matrix" reason).
func (r Role) IsValid() bool {
	for _, x := range AllRoles() {
		if x == r {
			return true
		}
	}
	return false
}

// ParseRole parses the string form used in Phase 1 JWT `roles[]`
// claims into a typed Role. Unknown strings produce an error rather
// than a zero-value Role; the matrix treats the zero value as deny.
func ParseRole(s string) (Role, error) {
	r := Role(s)
	if !r.IsValid() {
		return "", fmt.Errorf("authz: unknown role %q", s)
	}
	return r, nil
}

// Action is a typed enumeration of the platform-level operations
// surfaced in the §2.4 enforcement-point table and the §5 scoping
// table. Actions are the second half of the (role, action) key into
// the permission matrix. They are deliberately coarse-grained at the
// matrix level — finer-grained authorization (resource-ownership,
// time-bound checks) is the ABAC extension from §2.5 and lives in
// application code, not the matrix.
type Action string

const (
	// ActPlatformSettingsRead — read platform-wide settings in the
	// `public` schema (§2.4, §5 platform settings row).
	ActPlatformSettingsRead Action = "platform.settings.read"

	// ActPlatformSettingsWrite — write platform-wide settings (§2.4).
	ActPlatformSettingsWrite Action = "platform.settings.write"

	// ActTenantManage — create / update / delete tenants and tenant-
	// scoped configuration (org_settings, billing plan). Org Admin
	// scope; B1 platform admin always allowed.
	ActTenantManage Action = "tenant.manage"

	// ActTeamManage — invite / revoke / role-assign team members.
	// Org Admin scope; Provider/Consumer/Independent cannot.
	ActTeamManage Action = "tenant.team.manage"

	// ActBookingsRead — read bookings inside the tenant schema (§5
	// bookings row). Org roles and Provider have read access;
	// Consumer read scope is limited to own bookings at the
	// application layer (ABAC extension, not in the matrix).
	ActBookingsRead Action = "tenant.bookings.read"

	// ActBookingsWrite — create / update bookings. Provider creates
	// holds; Consumer confirms; Org Admin can act on any in the org.
	ActBookingsWrite Action = "tenant.bookings.write"

	// ActProviderProfileManage — provider self-manages availability
	// and profile (§2.1 Provider line). Org Admin can override.
	ActProviderProfileManage Action = "tenant.provider.manage"

	// ActConsumerProfileManage — consumer self-manages profile.
	// Org Admin can override.
	ActConsumerProfileManage Action = "tenant.consumer.manage"

	// ActOrgSettingsRead — read org_settings table in the tenant
	// schema (§5).
	ActOrgSettingsRead Action = "tenant.org_settings.read"

	// ActOrgSettingsWrite — write org_settings table in the tenant
	// schema (§5).
	ActOrgSettingsWrite Action = "tenant.org_settings.write"

	// ActTenantProvision — start infra provisioning on the SaaS/B1
	// /complete leg (TKT-384). Granted to B1PlatformAdmin only: the
	// bootstrap/operator credential owns the provisioning edge; the
	// FA tenant-admin assertion may not provision (ADR-041 D4).
	ActTenantProvision Action = "tenant.provision"

	// ActJourneyComplete — finalize a tenant at active on the FA
	// tenant-admin /complete leg with no provisioning (TKT-384).
	// Granted to OrgAdmin only. The first-admin email match is an
	// ABAC gate in journey.Service.CompleteTenant, not a matrix
	// decision.
	ActJourneyComplete Action = "tenant.journey.complete"
)

// AllActions returns every defined Action.
func AllActions() []Action {
	return []Action{
		ActPlatformSettingsRead,
		ActPlatformSettingsWrite,
		ActTenantManage,
		ActTeamManage,
		ActBookingsRead,
		ActBookingsWrite,
		ActProviderProfileManage,
		ActConsumerProfileManage,
		ActOrgSettingsRead,
		ActOrgSettingsWrite,
		ActTenantProvision,
		ActJourneyComplete,
	}
}

// IsValid reports whether a is a known Action.
func (a Action) IsValid() bool {
	for _, x := range AllActions() {
		if x == a {
			return true
		}
	}
	return false
}

// roleAction pairs a Role with an Action; used as the key into the
// matrix below.
type roleAction struct {
	role   Role
	action Action
}

// permissions is the §2.1 + §2.2 matrix encoded as an allow-list of
// (role, action) tuples. Anything not in this map is denied. The
// matrix is intentionally explicit: a tuple that ought to be allowed
// but is missing here is a deny, not a default-allow. This makes the
// contract auditable by inspection of the source — any reviewer can
// see exactly which role-action pairs are blessed.
//
// Mapping rationale (see docs/architecture/rbac-rls.md §2.1 + §2.2):
//
//   - B1PlatformAdmin: every platform + tenant action (cross-tenant
//     escape hatch for ops; §2.4 admin operations row), plus the
//     TKT-384 provisioning edge. The journey-completion edge stays
//     FA-only (ActJourneyComplete is NOT granted here).
//   - OrgAdmin: all tenant.* actions within its tenant (§2.1), plus
//     the TKT-384 FA journey-completion edge (ActJourneyComplete).
//   - OrgMember: read tenant data, write own profile, book sessions;
//     cannot manage the org or team.
//   - OrgViewer: read-only across the tenant.
//   - Provider: read/write bookings + own profile + org_settings read;
//     cannot manage the org or other team members.
//   - Consumer: read/write own bookings + own profile; read org
//     directory only via ABAC (not in matrix).
//   - Independent: same shape as Provider but in a separate schema
//     (§6); the matrix does not distinguish independent vs
//     org-provider — schema scoping is enforced by the search_path
//     setter, not the matrix.
var permissions = map[roleAction]struct{}{
	// B1PlatformAdmin — every action except the FA-only
	// ActJourneyComplete (TKT-384: two legs share /complete).
	{RoleB1PlatformAdmin, ActPlatformSettingsRead}:  {},
	{RoleB1PlatformAdmin, ActPlatformSettingsWrite}: {},
	{RoleB1PlatformAdmin, ActTenantManage}:          {},
	{RoleB1PlatformAdmin, ActTeamManage}:            {},
	{RoleB1PlatformAdmin, ActBookingsRead}:          {},
	{RoleB1PlatformAdmin, ActBookingsWrite}:         {},
	{RoleB1PlatformAdmin, ActProviderProfileManage}: {},
	{RoleB1PlatformAdmin, ActConsumerProfileManage}: {},
	{RoleB1PlatformAdmin, ActOrgSettingsRead}:       {},
	{RoleB1PlatformAdmin, ActOrgSettingsWrite}:      {},
	{RoleB1PlatformAdmin, ActTenantProvision}:       {},

	// OrgAdmin — every tenant.* action in its own tenant.
	{RoleOrgAdmin, ActTenantManage}:          {},
	{RoleOrgAdmin, ActTeamManage}:            {},
	{RoleOrgAdmin, ActBookingsRead}:          {},
	{RoleOrgAdmin, ActBookingsWrite}:         {},
	{RoleOrgAdmin, ActProviderProfileManage}: {},
	{RoleOrgAdmin, ActConsumerProfileManage}: {},
	{RoleOrgAdmin, ActOrgSettingsRead}:       {},
	{RoleOrgAdmin, ActOrgSettingsWrite}:      {},
	{RoleOrgAdmin, ActJourneyComplete}:       {},

	// OrgMember — read tenant data, manage own profile, write
	// bookings (e.g. a member who is also a Provider in the same
	// tenant would be assigned the Provider role explicitly per
	// §2.2; OrgMember alone cannot manage other members).
	{RoleOrgMember, ActBookingsRead}:          {},
	{RoleOrgMember, ActBookingsWrite}:         {},
	{RoleOrgMember, ActProviderProfileManage}: {},
	{RoleOrgMember, ActConsumerProfileManage}: {},
	{RoleOrgMember, ActOrgSettingsRead}:       {},

	// OrgViewer — read-only across the tenant.
	{RoleOrgViewer, ActBookingsRead}:    {},
	{RoleOrgViewer, ActOrgSettingsRead}: {},

	// Provider — read/write bookings + manage own provider profile
	// + read org settings.
	{RoleProvider, ActBookingsRead}:          {},
	{RoleProvider, ActBookingsWrite}:         {},
	{RoleProvider, ActProviderProfileManage}: {},
	{RoleProvider, ActOrgSettingsRead}:       {},

	// Consumer — read/write own bookings + own profile.
	{RoleConsumer, ActBookingsRead}:          {},
	{RoleConsumer, ActBookingsWrite}:         {},
	{RoleConsumer, ActConsumerProfileManage}: {},

	// Independent — equivalent to Provider (no org context; lives in
	// `ind_{provider_id}` schema per §3.4/§6). Schema scoping is the
	// setter's job.
	{RoleIndependent, ActBookingsRead}:          {},
	{RoleIndependent, ActBookingsWrite}:         {},
	{RoleIndependent, ActProviderProfileManage}: {},
}

// Permission returns the allow/deny decision for a (role, action)
// pair against the §2.1 + §2.2 matrix. The reason string is for
// logs and typed errors; callers MUST treat allow as allow regardless
// of the reason content.
//
// Decisions:
//   - role unknown to the matrix → deny, reason "role not in matrix".
//   - action unknown to the matrix → deny, reason "action not in
//     matrix".
//   - role × action tuple not in the allow-list → deny, reason
//     "no permission".
//   - tuple in the allow-list → allow, reason "ok".
//
// Deny-by-default is recorded in the TKT-052 Decision log.
func Permission(role Role, action Action) (allowed bool, reason string) {
	if !role.IsValid() {
		return false, "role not in matrix"
	}
	if !action.IsValid() {
		return false, "action not in matrix"
	}
	if _, ok := permissions[roleAction{role: role, action: action}]; !ok {
		return false, "no permission"
	}
	return true, "ok"
}
