package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Membership / role models — hexagonal ADAPTER DTOs (TKT-053 Seam 2).
//
// These Bun-tagged structs are the persistence shape of the
// membership aggregate: they exist so Bun can map
// public.users / public.memberships / public.b1_admins /
// public.invitations column-for-column against the
// 000003_rbac_membership migration. They are NOT the domain:
// the domain structs (authz.User, authz.TenantMembership,
// authz.RoleAssignment, authz.Invitation, authz.B1Admin in
// internal/authz/membership.go) are stdlib + google/uuid only
// and carry no Bun tags.
//
// The single conversion point between the two shapes is
// internal/authz/mapping.go, called by
// authz.BunMembershipRepository at every boundary crossing.
// The mapping lives in authz (not as methods here) so the
// dependency direction stays single (authz → models): methods
// here returning authz types would force models → authz and
// cycle against the repository's authz → models import. See
// the TKT-053 Decision log.
//
// Differences from the domain structs are deliberate, not drift:
//   - Membership.Role / Invitation.Role are plain strings here
//     (the migration's TEXT + CHECK constraint is the
//     enforcer); the domain uses typed authz.Role validated at
//     the mapping boundary (fail-closed ErrInvalidRole).
//   - User.Email / User.DisplayName are nullable (*string,
//     nullzero) here; the domain uses plain strings with nil
//     mapping to "" so domain consumers never nil-check.
//   - The table row is named Membership here vs
//     TenantMembership in the domain (the domain name says
//     what the row MEANS; the DTO name says what table it
//     MAPS).
//
// Per docs/architecture/rbac-rls.md §2.2, a user can hold different
// roles in different tenants (e.g. Alice is Org Admin in Tenant A and
// Independent Provider in Tenant B). Per §3.1, the tenant boundary is
// the schema — and that rule applies to TENANT-SCOPED tables
// (bookings, sessions, providers, consumers, org_settings) only.
// Membership / role tables are GLOBAL: they live in `public` because
// a user can hold memberships in multiple tenants, and a membership
// row cannot meaningfully live inside two tenant schemas.
//
// The membership row carries the tenant_id as a UUID column. That is
// NOT the same as a tenant_id column on a tenant-scoped table: a
// tenant-scoped table is owned by one tenant (its schema is the
// boundary), while a membership row references many tenants at once.
// This is the distinction rbac-rls.md §3.1 makes — recorded in
// TKT-052's Decision log so a future reviewer is not confused.
//
// Role string: text NOT NULL with a CHECK constraint accepting the
// seven values from internal/authz/matrix.go's AllRoles. We use
// text + CHECK rather than a Postgres ENUM type because enums are
// hard to evolve (ALTER TYPE) and a future role addition would
// require a migration. The 000003_rbac_membership.up.sql migration
// pins the CHECK constraint in SQL; the Go side carries no
// application-level role validation (the membership.go repository
// validates against authz.Role.IsValid() at the boundary).

// User is public.users.
//
// The user row is the platform-wide identity that membership rows
// reference. Phase 1 has the core minter own the user id (the JWT
// `sub`); the row exists so membership FKs and audit logging have
// a stable home. Phase 2 (Keycloak) will populate this row on
// first login.
//
// ID is uuid.UUID; the bun tag keeps `type:uuid` because bun's
// DiscoverSQLType does NOT recognise google/uuid's UUID type and
// would otherwise encode it as VARCHAR. See TKT-026 decision log.
//
// Email is intentionally nullable in v1: a Phase 1 core-minted user
// may not yet have an email (the OPAQUE-first profile in
// docs/architecture/auth.md does not require it). The TKT-049
// invite flow uses email to deliver invite tokens; the eventual
// NOT NULL is owned by a separate follow-up migration.
//
// DisplayName is intentionally nullable for the same reason: a
// freshly-created user row may not yet carry a name.
//
// EmailLookup is the TKT-127 blind index (HMAC-SHA256 of the folded
// email via OpenBao Transit, 000009): nullable so pre-dual-write
// rows stay valid; the phase-4 login path matches on it instead of
// the plaintext email.
type User struct {
	bun.BaseModel `bun:"table:public.users"`

	ID             uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Email          *string   `bun:"email,unique,nullzero"`
	EmailLookup    *string   `bun:"email_lookup,nullzero"`
	EncryptedEmail []byte    `bun:"encrypted_email,nullzero"`
	DisplayName    *string   `bun:"display_name,nullzero"`
	CreatedAt      time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt      time.Time `bun:"updated_at,notnull,default:now()"`
}

// Membership is public.memberships.
//
// One row per (user, tenant, role). Composite PK so a user can hold
// multiple distinct roles in a single tenant (the v1 permission
// matrix disallows this but the schema permits it; enforcement lives
// in code, not the DB). revoked_at NULL = active; non-NULL =
// revoked.
//
// granted_by records the actor that issued the grant (B1 admin, an
// org admin in the same tenant, etc.). Nullable so the bootstrap
// path (TKT-052 step 4) can write a row without claiming a granter.
// Same reasoning for revoked_by.
//
// The bun tag uses a composite primary key — bun encodes this as a
// PK constraint on (user_id, tenant_id, role). The composite is the
// primary natural key for "this user's role in this tenant"; we do
// not introduce a surrogate id.
type Membership struct {
	bun.BaseModel `bun:"table:public.memberships"`

	UserID    uuid.UUID  `bun:"user_id,pk,type:uuid,notnull"`
	TenantID  uuid.UUID  `bun:"tenant_id,pk,type:uuid,notnull"`
	Role      string     `bun:"role,pk,notnull"`
	GrantedAt time.Time  `bun:"granted_at,notnull,default:now()"`
	GrantedBy *uuid.UUID `bun:"granted_by,type:uuid,nullzero"`
	RevokedAt *time.Time `bun:"revoked_at,nullzero"`
	RevokedBy *uuid.UUID `bun:"revoked_by,type:uuid,nullzero"`
}

// IsActive reports whether the membership row is currently active
// (revoked_at is nil). This is the canonical "is the membership
// live" check; the repository layer's queries filter on this so a
// revoked membership is invisible to RequireRole / Roles lookups.
func (m Membership) IsActive() bool {
	return m.RevokedAt == nil
}

// B1Admin is public.b1_admins.
//
// One row per platform-wide B1 platform admin. We do NOT use the
// memberships table for B1 admins because (a) B1 admins have no
// tenant and memberships.tenant_id is NOT NULL by design, and (b)
// the revocation lifecycle is per-user (B1 platform admin status is
// platform-wide, not per-tenant) so a dedicated table is cleaner
// than overloading memberships with a NULL tenant.
type B1Admin struct {
	bun.BaseModel `bun:"table:public.b1_admins"`

	UserID    uuid.UUID  `bun:"user_id,pk,type:uuid,notnull"`
	GrantedAt time.Time  `bun:"granted_at,notnull,default:now()"`
	GrantedBy *uuid.UUID `bun:"granted_by,type:uuid,nullzero"`
	RevokedAt *time.Time `bun:"revoked_at,nullzero"`
	RevokedBy *uuid.UUID `bun:"revoked_by,type:uuid,nullzero"`
}

// IsActive reports whether the B1 admin row is currently active.
func (a B1Admin) IsActive() bool {
	return a.RevokedAt == nil
}

// Invitation is public.invitations.
//
// Pending team-invites that resolve to a memberships row on accept.
// TKT-049 owns the accept flow (consume the token, create the
// memberships row, mark accepted_at); this slice only creates the
// model so the §2.1 + §2.2 + §5 wiring has a place for the
// invitation step.
type Invitation struct {
	bun.BaseModel `bun:"table:public.invitations"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	TenantID       uuid.UUID  `bun:"tenant_id,notnull,type:uuid"`
	Email          string     `bun:"email,notnull"`
	EmailLookup    *string    `bun:"email_lookup,nullzero"`
	EncryptedEmail []byte     `bun:"encrypted_email,nullzero"`
	Role           string     `bun:"role,notnull"`
	Token          string     `bun:"token,notnull,unique"`
	ExpiresAt      time.Time  `bun:"expires_at,notnull"`
	AcceptedAt     *time.Time `bun:"accepted_at,nullzero"`
	AcceptedBy     *uuid.UUID `bun:"accepted_by,type:uuid,nullzero"`
	CreatedBy      *uuid.UUID `bun:"created_by,type:uuid,nullzero"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}

// IsAccepted reports whether the invitation has been accepted. A
// non-nil accepted_at is the canonical "this invitation is
// consumed" signal — the accept flow marks accepted_at as a
// separate step from creating the memberships row so the audit log
// records both events.
func (i Invitation) IsAccepted() bool {
	return i.AcceptedAt != nil
}

// MembershipPublicModels returns the Bun model instances for the
// RBAC membership tables. These models live in the `public` schema
// alongside Tenant; AutoMigrate against the default schema covers
// them in the same AutoMigrate call.
//
// Returns:
//   - User         (public.users)
//   - Membership   (public.memberships)
//   - B1Admin      (public.b1_admins)
//   - Invitation   (public.invitations)
//
// Note: Tenant is registered by PublicModels (see public.go). This
// function returns ONLY the membership/role models — the caller can
// append them to PublicModels() or iterate them separately. The
// runtime path does the append so the AutoMigrate call sees every
// public schema model in one registration.
func MembershipPublicModels() []any {
	return []any{
		(*User)(nil),
		(*Membership)(nil),
		(*B1Admin)(nil),
		(*Invitation)(nil),
	}
}
