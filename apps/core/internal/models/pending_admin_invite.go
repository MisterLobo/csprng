package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// PendingAdminInvite is public.pending_admin_invites — the
// platform-global, email-only pending row for a B1 first-admin
// pre-provisioning invite (TKT-141 Slice 2, ADR-025:51, :69).
//
// Why it exists, and why it is not public.invitations:
//
// ADR-025:51 requires the B1 first-admin invite to live in a
// "platform-global pending location keyed on email … consumed and
// destroyed at accept, never materializes a `users` row, and sits
// outside the anchor schema test's scope". It cannot live in a tenant
// schema because no tenant exists when B1 provisioning / sales issues
// it, and it cannot live in public.invitations because that table's
// `tenant_id` is NOT NULL (000003_rbac_membership.up.sql:277) — the
// exact reason the ADR says the pending location is not
// public.invitations. It is NOT the email anchor either: the anchor
// carries only {id, email_lookup, encrypted_email} and must never
// accrete (anchor_test.go fails on any added column), while this table
// carries the ISSUANCE state (who invited, which tenant is addressed,
// when it expires).
//
// Shape pins:
//
//   - tenant_slug, not tenant_id: the row is addressed to a tenant that
//     may not exist yet, and a UUID would be a lie (no row to point
//     at). The slug is the schema-naming identifier, so accept can
//     resolve the channel without any stored anchor↔tenant identity
//     join. This is NOT a tenant-scoped table, so the no-`tenant_id`
//     rule (rbac-rls.md §3.3, enforced for TenantModels()) does not
//     apply — the table is platform-global by construction.
//   - email + email_lookup + encrypted_email mirror the TKT-127/TKT-128
//     pair the platform uses: the tag is the lookup key (the plaintext
//     `email` on invitations is retained for SMTP) and the ciphertext
//     is the L3 `pii-email` payload TKT-128 decrypts at the send call.
//     These are EMAIL fields, not identity fields — the row holds no
//     user id, no credential and no `sub`.
//   - No accepted_at/accepted_by: the row is DESTROYED at accept
//     (ADR-025:51), so there is no consumed-state column to keep in
//     sync. Audit of the accept lives in the tenant's own rows plus the
//     audit log, not in a surviving global row.
//   - token UNIQUE: the bearer capability, crypto-random, platform-wide
//     (a token must resolve to exactly one pending row).
//   - expires_at NOT NULL: a first-admin capability is time-bounded, so
//     a stale row cannot sit open forever.
//   - No RLS: the table carries no tenant_id, so it is governed like
//     the other platform-wide tables (public.users, public.b1_admins,
//     public.tenants) and is deliberately absent from
//     db.ProtectedTables() (see that function's documented rule).
type PendingAdminInvite struct {
	bun.BaseModel `bun:"table:public.pending_admin_invites"`

	ID             uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	TenantSlug     string     `bun:"tenant_slug,notnull,type:text"`
	Email          string     `bun:"email,notnull,type:text"`
	EmailLookup    *string    `bun:"email_lookup,unique,nullzero,type:text"`
	EncryptedEmail []byte     `bun:"encrypted_email,nullzero,type:bytea"`
	Role           string     `bun:"role,notnull,type:text"`
	Token          string     `bun:"token,notnull,unique,type:text"`
	ExpiresAt      time.Time  `bun:"expires_at,notnull"`
	CreatedBy      *uuid.UUID `bun:"created_by,type:uuid,nullzero"`
	CreatedAt      time.Time  `bun:"created_at,notnull,default:now()"`
}
