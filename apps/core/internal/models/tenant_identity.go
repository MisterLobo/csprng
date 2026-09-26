package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Tenant-scoped identity (TKT-141 Slice 1, ADR-025 §§5–6).
//
// C-side marketplace participants (providers, consumers, independents)
// and B2 tenant admins enroll PER TENANT: one TenantUser row, one
// credential (one TenantIdent verifier row), and one grant set
// (TenantMembership rows) in each tenant they join. No identity row,
// credential, or `sub` is shared across tenants for these
// populations — even when it is the same human. B1 platform vendor
// staff keep shared identity (public.users anchor + public.memberships
// B1/operator grants); the anchor holds routing + SMTP keying ONLY
// (id, email_lookup, encrypted_email — see anchor_test.go) and must
// never accrete the columns below.
//
// Slice scope (S1): DDL only — Bun models + TenantModels()
// registration + tenant_template migration + EnsureTenantSchema birth
// (automatic via TenantModels). NO code populates these tables yet
// (S2 enrollment ceremonies own the writers); NO behavior change; NO
// RLS policies (the schema IS the boundary per architecture.md:93 and
// ADR-004:26 — tenant tables carry no tenant_id column and need no
// policy); NO tenant_id column on any table (models_test.go:72
// enforces it); NO SQL FOREIGN KEY clauses (the reviewed template
// carries no REFERENCES clauses — ddlparity would fail a SQL-side FK
// with no model counterpart, and every existing tenant-table relation
// is logical; the ERD labels them "logical, no FK").
//
// Column-shape pins (schema-review Q1, decided here with reasoning —
// see the TKT-141 decision log for the full rows):
//   - id type: surrogate UUID PK (gen_random_uuid) on users /
//     invitations, matching every other tenant table under the
//     TKT-148/TKT-154 entity-key convergence. No natural key exists
//     tenant-side (plaintext email lives on NO tenant table by
//     design), and UUID keeps the logical user_id references
//     type-identical across users/ident/memberships/invitations.
//   - email_lookup: NOT carried on tenant users. The anchor owns the
//     blind-index routing key; duplicating the HMAC tag per tenant
//     would plant the same tag in N schemas — a cross-tenant
//     correlator at rest (backups included) that §8 forbids
//     persisting. There is deliberately NO stored anchor↔tenant join:
//     the absence of the link IS the unlinkability property. S2
//     routes B2 global-start login via pick-tenant-then-authenticate
//     and C-side login via the tenant channel — never via a stored
//     join column.
//   - display_name home: tenant users.display_name (TEXT NOT NULL),
//     beside the provider/consumer display_names. Slice 0 dropped the
//     anchor display_name precisely because profile names live
//     tenant-side; the enrollment identity row is their home.
//   - timestamps: created_at/updated_at on users/ident/invitations
//     (TIMESTAMPTZ NOT NULL DEFAULT now(), the tenant-table
//     convention); memberships mirrors public.memberships exactly
//     (granted_at only — no created/updated), minus tenant_id.
//   - FK topology: logical only, no SQL FKs (parity gate + tenant
//     precedent above). ident.user_id, memberships.user_id, and
//     invitations.accepted_by/created_by reference users.id by
//     application-maintained UUID, enforced by S2 writers.
//   - wrapped_crk nullability: NULLABLE (nullzero, no empty-default).
//     Enrollment is a two-step ceremony — OPAQUE verifier first
//     (which needs the users row for ident.user_id and the grant
//     rows), CRK wrap second (TKT-125 Phase 1 order: wrap after
//     OPAQUE enrollment, then store). NOT NULL would force a dummy
//     wrap value (a lie) or defer every row until the client
//     completes the wrap round-trip (coupling the auth ceremony to
//     the key ceremony). NULL = "enrolled, CRK not yet wrapped";
//     S2 writers fill it, and a future NOT NULL converges like the
//     000004 slug pattern once every row carries one. No
//     wrapped_crk_nonce column here: the nonce pin belongs to ADR-026
//     (still in review) via TKT-181 — S1 must not pre-pin it; a later
//     additive ALTER is cheap.
//   - ident PK: in-schema PRIMARY KEY on sub (the per-tenant fresh
//     login identifier); the ADR-025:67 composite (tenant,
//     login-identifier) is satisfied with the tenant half supplied
//     by the schema itself (architecture.md:93), so no tenant column
//     exists to key on. The legacy global `sub TEXT PRIMARY KEY` on
//     public.opaque_records is the shape forbidden here — one
//     authority per verifier, tenant-local. UNIQUE(user_id) pins one
//     credential per enrollment (two verifier rows for one identity
//     would be two authorities — the same dual-authority argument
//     behind the S3 dual-read ban).
//   - invitations uniqueness: per-tenant UNIQUE(email_lookup)
//     (NULLs distinct — the in-schema equivalent of the 000013
//     partial-unique precedent: each tenant invites independently,
//     one pending invite per email within a tenant) plus UNIQUE
//     (token) mirroring public.
//   - No role/sub CHECKs in S1: a SQL-only CHECK would drift from the
//     EnsureTenantSchema-built tables (Bun cannot render CHECKs),
//     and the tables are write-inert until S2. Role/sub validation
//     belongs to the S2 ceremony writers (authz.Role.IsValid
//     boundary precedent) with TKT-149-mechanism CHECKs as the S2
//     follow-up — recorded in TKT-141, not silently dropped.
//
// Naming: TenantUser / TenantIdent / TenantMembership /
// TenantInvitation. The authz package owns domain TenantMembership
// (internal/authz/membership.go); these are the tenant-DTO shapes,
// and the S2 mapping boundary follows the TKT-053 seam pattern
// (mapping lives in authz, never as methods here, so models never
// imports authz).

// TenantUser is tenant.users — one row per enrollment in this tenant
// (ADR-025:66). TKT-125 Phase-1 home for wrapped_crk (TKT-125:151
// INSERT targets this table, never public.users).
//
// ID is uuid.UUID; the bun tag keeps `type:uuid` because bun's
// DiscoverSQLType does NOT recognise google/uuid's UUID type and
// would otherwise encode it as VARCHAR. See TKT-026 decision log.
type TenantUser struct {
	bun.BaseModel `bun:"table:users"`

	ID          uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	DisplayName string    `bun:"display_name,notnull,type:text"`
	WrappedCRK  []byte    `bun:"wrapped_crk,nullzero,type:bytea"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt   time.Time `bun:"updated_at,notnull,default:now()"`
}

// TenantIdent is tenant.ident — OPAQUE verifier records for this
// tenant's identities (ADR-025:67). Populated ONLY by fresh
// per-tenant enrollment ceremonies (S2); verifier rows are never
// ported, re-wrapped, or re-indexed server-side. No code populates
// this table yet — model + table only.
type TenantIdent struct {
	bun.BaseModel `bun:"table:ident"`

	Sub       string    `bun:"sub,pk,notnull,type:text"`
	UserID    uuid.UUID `bun:"user_id,notnull,unique,type:uuid"`
	Record    []byte    `bun:"record,notnull,type:bytea"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}

// TenantMembership is tenant.memberships — this tenant's role grants,
// readable from the tenant alone (ADR-025:68; export carries its own
// grants). public.memberships keeps B1/operator grants (untouched).
// Shape mirrors public.memberships minus tenant_id: composite PK
// (user_id, role); revoked_at NULL = active. No code populates this
// table yet — model + table only.
type TenantMembership struct {
	bun.BaseModel `bun:"table:memberships"`

	UserID    uuid.UUID  `bun:"user_id,pk,type:uuid,notnull"`
	Role      string     `bun:"role,pk,notnull,type:text"`
	GrantedAt time.Time  `bun:"granted_at,notnull,default:now()"`
	GrantedBy *uuid.UUID `bun:"granted_by,type:uuid,nullzero"`
	RevokedAt *time.Time `bun:"revoked_at,nullzero"`
	RevokedBy *uuid.UUID `bun:"revoked_by,type:uuid,nullzero"`
}

// IsActive reports whether the tenant membership row is currently
// active (revoked_at is nil) — the same canonical check as the public
// Membership shape.
func (m TenantMembership) IsActive() bool {
	return m.RevokedAt == nil
}

// TenantInvitation is tenant.invitations — tenant-bound invites
// (ADR-025:69); email-only pre-identity rows, nothing platform-global.
// Shape mirrors public.invitations minus tenant_id, with the 000013
// per-tenant uniqueness carried in-schema (UNIQUE email_lookup, NULLs
// distinct). No code populates this table yet — model + table only.
type TenantInvitation struct {
	bun.BaseModel `bun:"table:invitations"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	Email          string     `bun:"email,notnull,type:text"`
	EmailLookup    *string    `bun:"email_lookup,unique,nullzero,type:text"`
	EncryptedEmail []byte     `bun:"encrypted_email,nullzero,type:bytea"`
	Role           string     `bun:"role,notnull,type:text"`
	Token          string     `bun:"token,notnull,unique,type:text"`
	ExpiresAt      time.Time  `bun:"expires_at,notnull"`
	AcceptedAt     *time.Time `bun:"accepted_at,nullzero"`
	AcceptedBy     *uuid.UUID `bun:"accepted_by,type:uuid,nullzero"`
	CreatedBy      *uuid.UUID `bun:"created_by,type:uuid,nullzero"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}

// IsAccepted reports whether the tenant invitation has been accepted
// (non-nil accepted_at) — the same canonical check as the public
// Invitation shape.
func (i TenantInvitation) IsAccepted() bool {
	return i.AcceptedAt != nil
}
