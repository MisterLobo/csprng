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
//   - display_name home: the PARTY ROW (TKT-208a Q3, superseding the
//     Slice 1 home recorded here before): consumer
//     consumers.display_name, provider providers.display_name — both
//     already TEXT NOT NULL in the template. tenant.users.display_name
//     was a placeholder, not a home: its only writer stored the literal
//     "pending" ("the name arrives with the profile surface, TKT-103")
//     and no reader selected it, so 000040 DROPs it with no data move
//     (TKT-141 owner concurrence 2026-10-08, TKT-141:162). The profile
//     name now lands on the party row via the enrollment writer
//     (TKT-208c, same shared commit).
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

	ID         uuid.UUID `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	WrappedCRK []byte    `bun:"wrapped_crk,nullzero,type:bytea"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt   time.Time `bun:"updated_at,notnull,default:now()"`

	// ---- L1 identity-row crypto columns (TKT-125a, ADR-026 S3 :298-304) ----
	//
	// Additive, tenant-scoped, BYTEA, NULLABLE — same nullability argument as
	// WrappedCRK above, restated because the pin itself arrived late: 000025
	// deliberately withheld WrappedCRKNonce with the comment "ADR-026
	// unaccepted — TKT-181 owns the pin" (000025_tenant_identity.up.sql:48-49).
	// Both preconditions are now met (ADR-026 accepted; TKT-181 done), so the
	// column is OWED, not undecided — ADR-026 S3 :304 says so verbatim.
	//
	// NULL semantics, per ADR-026 S3 column table (:300-304):
	//
	//   - WrappedCRKNonce: 12 B CSPRNG per wrap, non-secret; NULL with
	//     WrappedCRK. §5 row 1 + §6:118 make the COLUMN the normative
	//     location — a nonce copy inside an envelope is a derived cache where
	//     "on conflict the column wins and a mismatch aborts with a generic
	//     error" (ADR-026 :122/:281). Never reused under one wrapping key:
	//     GCM reuse is a hard abort, not a warning (ADR-026 :116).
	//   - WrappedOwnDataKey: NULL = "enrolled, own-data key not yet wrapped".
	//     The S3 table records the identical two-step-ceremony reasoning used
	//     for WrappedCRK (:302) — NOT NULL would force a dummy wrap value or
	//     couple the auth ceremony to the key ceremony. No default:'[]' (see
	//     ADR-026 S7 :353 on why the providers.pubkey shape is not copied).
	//   - WrappedOwnDataKeyNonce: 12 B CSPRNG per wrap, non-secret (ADR-026:481
	//     registry row 8; purpose token `wrapped-own-data-key`, reserved).
	//   - OwnDataKEKSalt: 32 B CSPRNG per (person,tenant), non-secret — the
	//     HKDF-SHA256 salt for S5.1's own-data KEK, additive BYTEA NULL on
	//     this row (ADR-026:480, accepted 2026-10-05).
	//
	// WHY the identity row and not consumers or bookings — ADR-026:306-311,
	// which is the reasoning a reviewer needs here:
	//   - Doctrine + precedent: §5 row 1 places per-(person,tenant) key
	//     material at identity-row scope, and §6:125 fixes the binding
	//     referent as the tenant-local `sub`, never a global id or email.
	//   - `consumers` has no writer on the enrollment path (it is created only
	//     by the seed plan), so a key there would need a new row-creating
	//     path and would sit unlinkable to the identity that must authorize
	//     its read (ADR-026:309).
	//   - There is NO stored join from users.id to consumers.id, and
	//     bookings.consumer_id resolves to consumers.id, so a booking row
	//     cannot reference an identity-scoped key even if we wanted it to.
	//     Resolution is client-side by the authenticated tenant-local `sub`
	//     (ADR-026:310).
	//   - Counter-precedent addressed: the Provider's long-term key sits on
	//     the *profile* row because it is PUBLIC-FACING DH material peers fetch
	//     by handle; the consumer's own-data key is private to its owner and
	//     never fetched by a peer. "Public peer material on the party row,
	//     private owner material on the identity row" (ADR-026:311).
	//
	// Naming is `wrapped_own_data_key`, NOT `wrapped_consumer_lt_key`: §2
	// deleted every `lt_*` artifact token and its collapse is justified by the
	// TOTAL ABSENCE of such tokens; minting a new `lt_`-named key artifact
	// partially invalidates that evidence (ADR-026:312). `ciphertext_lt`'s
	// `lt` survives because it is a purpose label on a ciphertext column, not
	// a key-artifact name — different classes, and conflating them is the
	// confusion §7 exists to prevent (ADR-026:312).
	WrappedCRKNonce        []byte `bun:"wrapped_crk_nonce,nullzero,type:bytea"`
	WrappedOwnDataKey      []byte `bun:"wrapped_own_data_key,nullzero,type:bytea"`
	WrappedOwnDataKeyNonce []byte `bun:"wrapped_own_data_key_nonce,nullzero,type:bytea"`
	OwnDataKEKSalt         []byte `bun:"own_data_kek_salt,nullzero,type:bytea"`

	// ---- L1 root wrapping-key fetch columns (TKT-125f, ADR-026 §6) ----
	//
	// WHY (naming the ADR-026 section per migration-policy §1): these three
	// columns are the storage half of the §6 wrapping-AEAD pins the R5a
	// construction consumes — the fresh-96-bit-nonce-per-wrap rule
	// (ADR-026 §6:115-122, normative location :122 "first-class non-secret
	// columns"), the committing-AEAD + AAD-binding mandate (ADR-026 §6:114),
	// and the wrap_kid grammar (ADR-026 §6:107-108). The wrap itself is
	// TKT-125c (R5a pin, parent 2026-10-06 ACCEPTED row: HKDF-SHA256 wrapping
	// key from the OPAQUE export key + AES-256-GCM wrap); this slice stores
	// and serves its blobs, never deriving or unwrapping (ADR-001
	// non-unwrap rule, ADR-026 §3). Additive, tenant-scoped, BYTEA,
	// NULLABLE — the identical nullability argument as WrappedCRK above:
	// NULL = "enrolled, wrap not yet sealed". No default:'[]' (ADR-026 S7
	// :353 names the providers.pubkey fabricated-empty shape as the one NOT
	// to copy). Column names follow the TKT-125c wrap-shape vocabulary.
	WrappedRootKEK      []byte `bun:"wrapped_rootKEK,nullzero,type:bytea"`
	WrappedRootKEKNonce []byte `bun:"wrapped_rootKEK_nonce,nullzero,type:bytea"`
	RootKEKWrapSalt     []byte `bun:"rootKEK_wrap_salt,nullzero,type:bytea"`

	// ---- L1 KEK_identity wrap columns (TKT-125r, ADR-026 registry row 5) ----
	//
	// WHY (naming the ADR-026 section per migration-policy §1): these two
	// columns land ADR-026 registry row 5 — the wrapped-`KEK_identity`
	// residual §9 item 1 (:376) defers to "the same additive TenantUser
	// migration" — and this slice is its execution. Row 5 already pins
	// every value needed (AES-256-GCM, wrapping key `rootKEK`, purpose
	// `identity-crk-wrap`, the wrap_kid grammar
	// `tenant/{tid}/kek/identity/v1`), so no pin changes here: landing
	// the column discharges a deferral. No ADR amendment is required
	// (TKT-125r decision log, 2026-10-12).
	//
	// The wrap itself is produced by the client ceremony
	// (`wrapKekIdentity` + `buildIdentityWrapAad`); this slice stores
	// and serves the blob, never deriving or unwrapping it (ADR-001
	// non-unwrap rule, ADR-026 §3).
	//
	// NULLABLE, NO DEFAULT — the identical two-step-ceremony argument
	// the WrappedCRK comment above records and the 000033 nullability
	// ruling repeats verbatim: NULL = "enrolled, identity wrap not yet
	// sealed". NOT NULL would force a dummy wrap value (a lie) or
	// couple the auth ceremony to the key ceremony. No default:'[]'
	// (ADR-026 S7 :353 names that fabricated-empty shape as the one NOT
	// to copy). Crucially, NULL is the INITIAL STATE OF EVERY EXISTING
	// USER: rows sealed before this migration carry no identity wrap,
	// so the absent leg is the steady state, not an edge case — which
	// is why both transport legs treat an absent position as
	// "deferred, never fabricated" and why the fetch completeness gate
	// stays scoped to positions 1-5 (the 9-11 precedent).
	//
	// SHAPE: 12 B fresh CSPRNG nonce per wrap, non-secret, first-class
	// COLUMN per the ADR-026 §6:115-122 normative location (:122) —
	// never a nonce copy inside the envelope.
	WrappedKekIdentity      []byte `bun:"wrapped_kek_identity,nullzero,type:bytea"`
	WrappedKekIdentityNonce []byte `bun:"wrapped_kek_identity_nonce,nullzero,type:bytea"`
}

// UserFetchBundle is the opaque ten-blob bundle the FetchWrappedKeys
// transport serves from tenant.users (TKT-125f, extended to positions
// 6-8 of the identity row by TKT-125o and to the identity-wrap pair by
// TKT-125r). Positions are fixed and documented here so the transport
// layer never spells column identifiers: Crk is the identity-row
// wrapped blob with its first-class
// nonce CrkNonce; RootKek is the R5a-wrapped per-(person,tenant) blob
// with its nonce RootKekNonce and the wrapping-key salt RootKekSalt;
// OwnDataKey is the S5.1 own-data blob with its nonce OwnDataKeyNonce
// and the own-data KEK salt OwnDataKEKSalt (the blob alone is
// unopenable: the KEK is HKDF over the CRK with that salt, per TKT-226
// and ADR-026:481, so the three own-data positions travel together);
// KekIdentity is the ADR-026 registry-row-5 blob wrapped under rootKEK
// with its first-class nonce KekIdentityNonce.
// Every position is ciphertext or non-secret salt (ADR-026 §6) —
// nothing here is interpretable server-side, and no server path
// unwraps, re-keys, or otherwise opens any position (ADR-001
// non-unwrap rule, ADR-026 §3).
type UserFetchBundle struct {
	Crk          []byte
	CrkNonce     []byte
	RootKek      []byte
	RootKekNonce []byte
	RootKekSalt  []byte

	// ---- Own-data positions (TKT-125o, ADR-026 S3 :300-304 / S5.1) ----
	//
	// Served OUTSIDE the transport completeness gate by design: these
	// columns are NULLABLE with NULL = "enrolled, own-data key not yet
	// wrapped" (the same two-step-ceremony reasoning as WrappedCRK),
	// so gating them would collapse a not-yet-wrapped caller onto the
	// generic miss. The fetch transport copies them verbatim and never
	// interprets them.
	OwnDataKey      []byte
	OwnDataKeyNonce []byte
	OwnDataKEKSalt  []byte

	// ---- KEK_identity wrap positions (TKT-125r, ADR-026 registry row 5) ----
	//
	// The identical outside-the-gate ruling as the own-data triple
	// above, for the identical reason: these columns are NULLABLE with
	// NULL = "enrolled, identity wrap not yet sealed", and NULL is the
	// initial state of EVERY row sealed before TKT-125r. Gating them
	// with positions 1-5 would turn every pre-ticket user's fetch into
	// the generic miss — precisely the collapse the 9-11 precedent
	// exists to prevent. The fetch transport copies them verbatim; an
	// empty position is served as empty, never as a miss and never as
	// a fabricated blob.
	KekIdentity      []byte
	KekIdentityNonce []byte
}

// FetchBundle returns the row's opaque fetch bundle. It performs no
// transformation on the positions — they travel exactly as stored.
func (u *TenantUser) FetchBundle() UserFetchBundle {
	if u == nil {
		return UserFetchBundle{}
	}
	return UserFetchBundle{
		Crk:              append([]byte(nil), u.WrappedCRK...),
		CrkNonce:         append([]byte(nil), u.WrappedCRKNonce...),
		RootKek:          append([]byte(nil), u.WrappedRootKEK...),
		RootKekNonce:     append([]byte(nil), u.WrappedRootKEKNonce...),
		RootKekSalt:      append([]byte(nil), u.RootKEKWrapSalt...),
		OwnDataKey:       append([]byte(nil), u.WrappedOwnDataKey...),
		OwnDataKeyNonce:  append([]byte(nil), u.WrappedOwnDataKeyNonce...),
		OwnDataKEKSalt:   append([]byte(nil), u.OwnDataKEKSalt...),
		KekIdentity:      append([]byte(nil), u.WrappedKekIdentity...),
		KekIdentityNonce: append([]byte(nil), u.WrappedKekIdentityNonce...),
	}
}

// SetFetchBundle stores the opaque fetch bundle positions onto the row.
// Test/seed scaffolding only: production rows are written by the client
// wrap ceremonies (TKT-125c/TKT-125d), never by the server. Mirrors
// FetchBundle over all ten identity-row positions (TKT-125o added the
// own-data triple, TKT-125r the identity-wrap pair); a bundle that
// carries no own-data or identity positions leaves those columns NULL —
// the "enrolled, not yet wrapped" state the fetch transport serves as
// empty positions.
func (u *TenantUser) SetFetchBundle(b UserFetchBundle) {
	if u == nil {
		return
	}
	u.WrappedCRK = append([]byte(nil), b.Crk...)
	u.WrappedCRKNonce = append([]byte(nil), b.CrkNonce...)
	u.WrappedRootKEK = append([]byte(nil), b.RootKek...)
	u.WrappedRootKEKNonce = append([]byte(nil), b.RootKekNonce...)
	u.RootKEKWrapSalt = append([]byte(nil), b.RootKekSalt...)
	u.WrappedOwnDataKey = append([]byte(nil), b.OwnDataKey...)
	u.WrappedOwnDataKeyNonce = append([]byte(nil), b.OwnDataKeyNonce...)
	u.OwnDataKEKSalt = append([]byte(nil), b.OwnDataKEKSalt...)
	u.WrappedKekIdentity = append([]byte(nil), b.KekIdentity...)
	u.WrappedKekIdentityNonce = append([]byte(nil), b.KekIdentityNonce...)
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

	// Verification state (TKT-103e; the shape ruled by TKT-103a 2026-10-13,
	// the TABLE re-ruled by ADR-038 revision round 1). Current-state only:
	// the transition history rides the audit trail, not a second table. All
	// six are NULLABLE — a membership that predates verification, or whose
	// tenancy never required it, carries no value. The vocabulary lives in
	// apps/core/internal/policy/verification.go; the field is a plain string
	// so the models package does not depend on policy.
	VerificationStatus      *string    `bun:"verification_status,nullzero"`
	VerifiedAt              *time.Time `bun:"verified_at,nullzero"`
	VerificationExpiresAt   *time.Time `bun:"verification_expires_at,nullzero"`
	VerifiedBy              *uuid.UUID `bun:"verified_by,type:uuid,nullzero"`
	RejectionReason         *string    `bun:"rejection_reason,nullzero"`
	VerifiedRequirementList *string    `bun:"verified_requirement_list,nullzero"`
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
