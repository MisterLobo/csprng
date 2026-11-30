package authz

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Tenant-scoped identity (TKT-141 Slice 2, ADR-025 §§4–6).
//
// WHAT THIS FILE IS FOR
//
// Slice 1 (commit ccaf788) shipped the four tenant tables as models +
// DDL with NO writer and NO reader. This file is the writer/reader
// seam for them: the per-tenant ceremony that materializes one
// identity inside one tenant, and the channel-scoped lookup that
// resolves a presented login identifier to an identity AND its roles
// using that tenant's tables alone.
//
// The seam is deliberately NARROW and tenant-scoped. It is not a
// widening of MembershipRepository (the shared/global read contract the
// hot mint/resolve paths consume) and not a widening of
// OpaqueRecordStore: the pii.go capability precedent applies — a store
// that lacks a tenant capability fails the channel path LOUD
// (ErrTenancyUnavailable), it never falls back to the shared store.
// The fallback is the thing this model forbids: a channel miss that
// consults global rows answers "does this human exist elsewhere", and
// two stores holding one verifier is the dual-authority class
// ADR-025:111 bans.
//
// WHAT S2 DOES NOT DO HERE
//
//   - It does not serve the verifier. `ident.record` is written by the
//     ceremony but READ by nobody in S2: the channel-scoped verifier
//     read (and the `public.opaque_records` demotion) is S3, whose DRI
//     is security and whose prerequisites are the `opaque_records
//     .user_id` ruling and the per-tenant blind-index tag confirmation
//     (ADR-025:109, :121). S2 reads only identity columns —
//     `ident.sub`, `ident.user_id`, `memberships.role`.
//   - It does not store any anchor↔tenant link. There is deliberately
//     no email column, no `email_lookup` and no anchor id on any tenant
//     identity table (the S1 pin, tenant_identity.go:43-51): the
//     absence of the link IS the unlinkability property, and §8 forbids
//     persisting a cross-tenant correlator (ADR-025:85). The
//     derivation below is one-way and stores nothing.
//   - It does not add RLS. The schema IS the boundary
//     (architecture.md:93, ADR-004:26); tenant tables carry no
//     `tenant_id` and need no policy.

// ErrTenantIdentityNotFound is the tenant-scoped miss: no identity in
// THIS tenant carries the presented login identifier. Callers collapse
// it onto the same generic denial as an unknown subject, a wrong
// credential, or an identity that lives in a different tenant — the
// no-oracle rule. It never reaches the wire.
var ErrTenantIdentityNotFound = errors.New("authz: tenant identity not found")

// TenantIdentity is the resolved tenant-local identity: the
// `tenant.ident` row (login identifier + user id) plus that user's
// ACTIVE roles from `tenant.memberships`.
//
// TenantID is the server-resolved channel tenant (the schema is the
// boundary, so no tenant column exists — the value is carried for
// audit/wiring and for the minted claims, never read from a row).
// LoginID is the tenant-local `sub`: the fresh per-enrollment
// identifier the client presents on this tenant's door. It is
// byte-exact everywhere (it carries no "@", so NormalizeEmail's
// email-shaped fold never applies to it).
type TenantIdentity struct {
	UserID   uuid.UUID
	LoginID  string
	TenantID uuid.UUID
	Roles    []Role
}

// HasRole reports whether the identity holds an active role.
func (i TenantIdentity) HasRole(role Role) bool {
	for _, r := range i.Roles {
		if r == role {
			return true
		}
	}
	return false
}

// SortedRoleStrings returns the identity's roles as sorted strings —
// the exact shape MintCoreJWT puts in a claim, so a channel-scoped
// derivation and the minter cannot disagree about role order.
func (i TenantIdentity) SortedRoleStrings() []string {
	out := make([]string, 0, len(i.Roles))
	for _, r := range i.Roles {
		out = append(out, string(r))
	}
	sort.Strings(out)
	return out
}

// TenantEnrollment is one ceremony input: the identity to materialize
// INSIDE one tenant.
//
// The credential (Record) is the OPAQUE envelope for THIS tenant only.
// The same human enrolling in another tenant presents a different
// envelope and gets a different LoginID and a different UserID — the
// per-tenant containment ADR-025:29/:35 requires. Roles never come
// from the client: Role is a server constant or the server-stored
// invite row's role, exactly as on the TKT-102 path.
type TenantEnrollment struct {
	// Channel is the server-resolved tenant the identity belongs to.
	Channel TenantChannel
	// UserID is the DERIVED tenant-local user id
	// (DeriveTenantUserID) — never the anchor row id, which would be
	// identical across tenants (an at-rest cross-tenant correlator).
	UserID uuid.UUID
	// LoginID is the FRESH per-tenant `sub` minted for this
	// ceremony (NewTenantLoginID). It is the tenant's login
	// identifier and is never shared or recycled across tenants.
	LoginID string
	// Role is the server-resolved membership role for this audience.
	Role Role
	// Record is the tenant-local OPAQUE verifier envelope.
	Record []byte
	// DisplayName is the tenant-side profile name. Its home is the
	// PARTY row (consumers.display_name / providers.display_name —
	// TKT-208a Q3), NOT tenant.users: the enrollment ceremony carries
	// it in flight and the TKT-208c party-row writer lands it in the
	// same transaction as the identity triple. Empty means the
	// ceremony does not know it yet and the writer stores the
	// "pending" placeholder the dropped users.display_name writer
	// used; the profile surface (TKT-103) replaces it.
	DisplayName string
	// BoundEmail is the normalized email the ceremony is running FOR.
	// It is NEVER written to a tenant table — no tenant identity table
	// carries an email or an email lookup (the S1 pin: the anchor owns
	// blind-index routing, and a per-tenant tag would be a cross-tenant
	// correlator at rest). It exists only in flight, so the accept
	// branch can check the ceremony against the invite row's bound
	// address (ADR-025 §3 issuer rule) and so the caller can address
	// SMTP. Keep it out of any persisted struct.
	BoundEmail string
	// IdentOnly is a flight-only marker for the TKT-396 verified
	// capability path: auto-release already wrote the users row, the
	// c.independent membership and the providers row, so the ceremony
	// writes ONLY the ident row (sub → user_id → verifier) and reads
	// the stored grants back. It is never persisted. The no-token
	// consumer path leaves it false and keeps every write byte-identical.
	IdentOnly bool
}

// TenantIdentityStore is the tenant-scoped identity seam.
//
// Every method takes the channel, and no method can reach a global
// table: that is what makes the regime dispatch structural rather than
// conventional (see tenant_channel.go). Misses are
// ErrTenantIdentityNotFound; every other error is a storage failure
// and must fail closed as unavailable, never as a denial.
type TenantIdentityStore interface {
	// LookupIdentity resolves the presented tenant-local login
	// identifier inside one tenant: `ident` (sub → user_id) then that
	// user's ACTIVE `memberships` rows. A login identifier that is
	// unknown HERE — including one that is perfectly valid in another
	// tenant — is ErrTenantIdentityNotFound, indistinguishable at the
	// boundary from an unknown subject.
	LookupIdentity(ctx context.Context, ch TenantChannel, loginID string) (TenantIdentity, error)

	// LookupIdentityByUserID resolves the identity a DERIVED user id
	// already owns inside one tenant — the same read as LookupIdentity,
	// entered by `ident.user_id` instead of `ident.sub`.
	//
	// It exists because a C-side login starts from an EMAIL
	// (ADR-025:47), and the tenant store holds no email column by design
	// (no cross-tenant correlator at rest, TKT-141 S1). The email
	// therefore reaches the tenant through the anchor plus the one-way
	// derivation — `BlindIndexEmailLookup` → `public.users.id` →
	// `DeriveTenantUserID` — and arrives here as a user id. See
	// TenantIdentityForEmailInChannel.
	//
	// The tenancy gate is identical to LookupIdentity's: an `ident` row
	// whose `memberships` grant is gone resolves to
	// ErrTenantIdentityNotFound, so a revoked identity is
	// indistinguishable from an unknown one.
	LookupIdentityByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error)

	// EnsureIdentity materializes the tenant triple (users + ident +
	// memberships) idempotently and returns the identity plus whether
	// this call created it. Convergence rules:
	//   - existing `ident` row for the same LoginID: converge onto its
	//     user; equal Record bytes → replay success, different bytes →
	//     ErrEnrollmentDenied (the clobber guard, kept per tenant —
	//     one identity has one credential).
	//   - existing identity for the same UserID with a DIFFERENT
	//     LoginID (a re-run ceremony for the same human in the same
	//     tenant, possible because a fresh sub is minted per
	//     ceremony): equal Record bytes → resume, converge onto the
	//     established identity and keep its LoginID (one identity,
	//     one credential — never a second account in one tenant);
	//     different bytes → ErrEmailAlreadyTaken (TKT-331i user
	//     ruling: the derived UserID comes from the anchor, i.e. the
	//     validated (tenant, blind tag) of the presented email, so a
	//     different credential presenting it is a DIFFERENT subject
	//     claiming an established identity — a named cross-identity
	//     conflict, not the generic denial; no row is consumed).
	//   - no rows: insert users, then ident, then memberships.
	EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error)

	// AcceptTenantInvitation is the TENANT-BOUND branch of the
	// invite-accept path (ADR-025:112). One call, one transaction:
	// read this tenant's `invitations` row for the token, validate it
	// (unaccepted, unexpired, bound email matches, role in the matrix
	// and not a B1 role), materialize the invitee's tenant identity
	// from req, then mark the invite accepted. The order is
	// identity-then-consume on purpose: a crash between the two leaves
	// the invite unconsumed and the identity established, so a retry
	// converges (EnsureIdentity resume) instead of forking a second
	// identity or losing the grant.
	//
	// Misses and failures collapse the same way the enrollment unit's
	// deny does: unknown token, expired, already accepted, wrong-email
	// binding and an invalid role all deny indistinguishably at the
	// boundary (typed errors here, ErrInvitation* — the caller owns
	// the wire mapping), and NOTHING is materialized on a deny.
	AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error)

	// AcceptPendingAdminInvite is the B1 FIRST-ADMIN branch of the
	// accept path (ADR-025:51, :112). The token is a platform-global
	// pending row (no tenant existed when B1 provisioning / sales
	// issued it), addressed to a tenant slug; at accept the row is
	// validated, the invitee's identity is materialized as a
	// TENANT-scoped identity in that tenant (B2 tenant admins enroll
	// per tenant — the 2026-09-25 supersession), and the pending row
	// is consumed AND DESTROYED, all in one transaction on the
	// tenant's handle (the pending table is addressed schema-
	// qualified from the same connection).
	//
	// Destroy-rather-than-mark is the crash-safety property: the
	// transaction either commits identity+destroy together or rolls
	// both back, so a retry resumes from an intact invite instead of
	// forking a second first admin or losing the seat.
	AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error)
}

// TenantVerifierReader is the channel-scoped OPAQUE verifier-read seam
// (TKT-141 S3b, security DRI rulings 1 of 4 clause (d) + ADR-025:67/:111).
//
// A channeled request resolves its verifier from its OWN tenant's
// `ident` table, keyed by that tenant's own `sub` (the fresh
// per-ceremony login identifier), for fresh-ceremony rows only. The
// seam is READ-ONLY and NARROW: one optional method on the tenant
// store, following the pii.go capability precedent
// (UserIDRecordStore / BlindIndexUserResolver) — a repository without
// the capability fails the channeled read LOUD
// (ErrTenancyUnavailable), never by falling back to the shared
// `public.opaque_records` table, and a channeled read never touches
// OpaqueRecordStore in either direction (dual-read forbidden).
//
// Freshness is structural, not asserted here: the only writers of
// tenant `ident` are the ceremonies (EnsureIdentity + the two accept
// branches), and ADR-025:67 forbids porting, re-wrapping or
// re-indexing a verifier server-side. A row that arrives without a
// ceremony-minted grant (a port, a re-wrap, an orphan) carries bytes
// but no tenancy, so the resolve layer refuses it at the tenancy gate
// (the TKT-101 orphan rule — orphans re-enroll, never backfill).
//
// Misses are ErrTenantIdentityNotFound (callers collapse them onto
// the dummy path, indistinguishable from an unknown subject); every
// other error is a storage failure and must fail closed as
// unavailable, never as a denial. Returned bytes are a copy —
// callers must never retain or mutate the store's credential-adjacent
// bytes across the boundary.
type TenantVerifierReader interface {
	// GetTenantVerifier returns a copy of the verifier bytes stored
	// for loginID inside the channel's tenant, or
	// ErrTenantIdentityNotFound when this tenant holds no such row.
	GetTenantVerifier(ctx context.Context, ch TenantChannel, loginID string) ([]byte, error)
}

// TenantInvitationRow is the tenant-scoped invitation row
// (`tenant.invitations`, ADR-025:69): the email-only pre-identity
// capability a tenant's own admin issues to the next tenant admin or
// to an org-managed provider. There is no `users` row behind it —
// journey code must never require one (ADR-025:51).
type TenantInvitationRow struct {
	ID             uuid.UUID
	Channel        TenantChannel
	Email          string // normalized (NormalizeEmail fold, both sides)
	Role           Role
	Token          string
	ExpiresAt      time.Time
	AcceptedAt     *time.Time
	AcceptedBy     *uuid.UUID
	CreatedBy      *uuid.UUID
	EncryptedEmail string
	EmailLookup    string
}

// IsAccepted reports whether the tenant invitation was consumed.
func (i TenantInvitationRow) IsAccepted() bool { return i.AcceptedAt != nil }

// IsExpired reports whether the tenant invitation is past its expiry.
func (i TenantInvitationRow) IsExpired(now time.Time) bool { return !now.Before(i.ExpiresAt) }

// PendingAdminInvite is the platform-global pending row for a B1
// first-admin pre-provisioning invite (ADR-025:51). It is EMAIL-ONLY
// and platform-global because no tenant exists when B1 provisioning /
// sales issues it, so no `tenant_{id}` table can hold it; it never
// materializes a `users` row by itself, and it is consumed AND
// DESTROYED at accept.
//
// The row carries the tenant slug it addresses (it is "already
// addressed to a tenant", ADR-025:69) — that is what lets accept
// resolve the channel without any stored anchor↔tenant join and
// without a pre-auth listing.
type PendingAdminInvite struct {
	ID             uuid.UUID
	TenantSlug     string
	Email          string
	Role           Role
	Token          string
	ExpiresAt      time.Time
	CreatedBy      *uuid.UUID
	CreatedAt      time.Time
	EmailLookup    string
	EncryptedEmail string
}

// IsExpired reports whether the pending invite is past its expiry.
func (i PendingAdminInvite) IsExpired(now time.Time) bool { return !now.Before(i.ExpiresAt) }

// PendingAdminInviteStore is the platform-global pending-invite seam
// (B1 first-admin branch of the accept path, ADR-025:51/:112).
//
// It is SEPARATE from TenantIdentityStore on purpose: the two invite
// populations are disjoint and must never be probed as a fallback
// chain for a DENIAL. Peek exists only so the accept path can learn
// WHICH tenant a pending row addresses (so the channel can be resolved
// before the authoritative transaction); it authorizes nothing, and
// AcceptPendingAdminInvite re-reads the row FOR UPDATE inside that
// transaction.
type PendingAdminInviteStore interface {
	// PeekPendingAdminInvite reads a pending row WITHOUT consuming it
	// (to learn the tenant slug the row addresses, so the channel can
	// be resolved before the authoritative transaction). A miss is
	// ErrInvitationNotFound.
	PeekPendingAdminInvite(ctx context.Context, token string) (PendingAdminInvite, error)
	// CreatePendingAdminInvite persists a B1-issued pending row and
	// returns the populated row. This is the provisioning/sales door
	// (the email is bound, no tenant identity exists yet — ADR-025:51
	// forbids materializing one here).
	CreatePendingAdminInvite(ctx context.Context, inv PendingAdminInvite) (PendingAdminInvite, error)
}

// tenantIdentityNamespace is the v5 purpose string that partitions
// derived tenant user ids from every other UUID use. Frozen by the
// same rule as the independent-scope namespace: changing it forks
// every existing tenant identity.
const tenantIdentityNamespace = "csprng-tenant-identity:"

// tenantLoginIDBytes is the entropy of a fresh tenant-local login
// identifier. 32 bytes → 43 base64url characters, well inside Signal's
// MAX_SUB_LEN (records.go MaxSubLen = 256), and unguessable: the login
// identifier is the only thing a tenant-channel login presents before
// the credential ceremony runs.
const tenantLoginIDBytes = 32

// NewTenantLoginID mints a FRESH tenant-local login identifier
// (ADR-025:67: verifier rows are "populated ONLY by fresh per-tenant
// enrollment ceremonies"; :51 + ADR-017 §7: fresh `sub` per re-enroll,
// never recycled).
//
// Freshness is the isolation property: the same human's identifiers in
// two tenants are unrelated values, so no stored or presented
// identifier can correlate the tenancies. It is crypto-random, so the
// value carries no email, tenant or timestamp structure (a derivable
// identifier would be a correlator by construction).
func NewTenantLoginID() (string, error) {
	buf := make([]byte, tenantLoginIDBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("mint tenant login id: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// DeriveTenantUserID derives the tenant-local user id for one
// (human, tenant) pair: a v5 UUID over the anchor row id and the
// channel's schema (the tenant boundary).
//
// It is DERIVED, not random, for two properties at once:
//
//  1. Retry/resume converges. A crashed ceremony re-derives the same
//     id, so no parallel identity and no orphaned `ident` row — the
//     same determinism argument that already carries scopeForUser
//     (enrollment.go).
//  2. One identity per (human, tenant) is enforceable AT THE
//     CEREMONY. A re-run ceremony for the same human in the same
//     tenant collides on `ident.user_id`'s UNIQUE and converges onto
//     the established identity (see TenantIdentityStore.EnsureIdentity),
//     so a tenant never accumulates a second account for one human.
//
// Across tenants the schema differs, so the same human gets distinct
// ids — the isolation property. The derivation is one-way (v5 UUID) and
// STORES NOTHING: no tenant table ever holds the anchor id, so the
// anchor↔tenant link S1 refused to create stays absent. The anchor row
// id is the anchor's own per-email key (public.users.id), which is
// already the anchor's identifier and never crosses into a tenant
// schema except as this one-way input.
//
// RESIDUAL, stated so nobody reads more into it than it says (TKT-141
// F4, recorded in the ticket's §6 residual list): "stored nowhere" is
// not "unlinkable". A v5 derivation is a pure function of a FROZEN,
// PUBLIC namespace and (anchor row id, channel scope key), so anyone who
// holds an anchor row id and knows a tenant slug can recompute that
// tenant's user id — the anchor↔tenant mapping is COMPUTABLE, not
// merely unstored. What the derivation buys is that the mapping is not
// stored, not indexed, and not queryable anywhere (no join column, no
// backfill, no operator read path), and what protects it is the trust
// assumption that the anchor and the tenant directory are not both
// readable by one untrusted party. Changing the derivation to break
// that recomputability would fork every existing tenant identity, so it
// is a recorded residual for the security owner, not a S2 change.
//
// anchorID must be non-nil and the channel must be resolved; both are
// caller obligations and both are fail-closed here.
func DeriveTenantUserID(anchorID uuid.UUID, ch TenantChannel) (uuid.UUID, error) {
	if anchorID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: anchor id is required to derive a tenant identity", ErrEnrollmentInvalid)
	}
	if ch.IsZero() {
		return uuid.Nil, fmt.Errorf("%w: resolved channel is required to derive a tenant identity", ErrNoTenantChannel)
	}
	name := anchorID.String() + "|" + ch.ScopeKey()
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(tenantIdentityNamespace+name)), nil
}

// InMemoryTenantIdentityStore is the hermetic TenantIdentityStore. It
// keeps one bucket per channel schema, which is what makes the
// unlinkability negatives testable at the unit level: a lookup in
// channel A physically cannot see channel B's rows, because there is
// no code path from one bucket to the other.
//
// Extra assertion helpers (SeedIdentity, IdentityCount, Invite,
// Pending) live on the struct, NOT the interface, so production impls
// stay narrow.
type InMemoryTenantIdentityStore struct {
	mu        sync.Mutex
	bySchema  map[string]*tenantSchemaBucket
	pending   map[string]PendingAdminInvite
	consumed  map[string]bool
	now       func() time.Time
	NewUserID func() uuid.UUID // test hook; default uuid.New (row ids)
	NewID     func() uuid.UUID
	// BlindIndex is the HMAC blind-index sealer the pending-invite
	// accept paths derive the bound-email tag through (field
	// injection, set post-construction; the same field shape as
	// BunTenantIdentityStore, TKT-318). A nil BlindIndex fails
	// closed on tagged rows; tag-less legacy rows keep the
	// EqualFold fallback and never reach the sealer.
	BlindIndex BlindIndexer
}

type tenantSchemaBucket struct {
	byLoginID  map[string]TenantIdentity
	byUserID   map[uuid.UUID]string // user id → established login id
	records    map[string][]byte    // login id → verifier bytes
	roles      map[uuid.UUID][]Role
	invites    map[string]TenantInvitationRow
	displayNam map[uuid.UUID]string
	// TKT-396: in-memory model of the auto-release rows the capability
	// claims, so VerifyAutoReleaseRows can prove the exact tuple before
	// the ident write. autoProviders maps provider id → user id.
	autoUsers     map[uuid.UUID]struct{}
	autoProviders map[uuid.UUID]uuid.UUID
}

// NewInMemoryTenantIdentityStore returns an empty store.
func NewInMemoryTenantIdentityStore() *InMemoryTenantIdentityStore {
	return &InMemoryTenantIdentityStore{
		bySchema: make(map[string]*tenantSchemaBucket),
		pending:  make(map[string]PendingAdminInvite),
		consumed: make(map[string]bool),
	}
}

func (s *InMemoryTenantIdentityStore) clock() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

func (s *InMemoryTenantIdentityStore) mintID() uuid.UUID {
	if s != nil && s.NewID != nil {
		return s.NewID()
	}
	return uuid.New()
}

func (s *InMemoryTenantIdentityStore) bucket(ch TenantChannel) *tenantSchemaBucket {
	if s.bySchema == nil {
		s.bySchema = make(map[string]*tenantSchemaBucket)
	}
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		b = &tenantSchemaBucket{
			byLoginID:     make(map[string]TenantIdentity),
			byUserID:      make(map[uuid.UUID]string),
			records:       make(map[string][]byte),
			roles:         make(map[uuid.UUID][]Role),
			invites:       make(map[string]TenantInvitationRow),
			displayNam:    make(map[uuid.UUID]string),
			autoUsers:     make(map[uuid.UUID]struct{}),
			autoProviders: make(map[uuid.UUID]uuid.UUID),
		}
		s.bySchema[ch.ScopeKey()] = b
	}
	return b
}

// SeedIdentity inserts a tenant-local identity directly (test helper;
// NOT part of TenantIdentityStore) so login-side tests can set up
// state without running a ceremony. roles may be nil for an identity
// with no active grant (which must then deny).
func (s *InMemoryTenantIdentityStore) SeedIdentity(ch TenantChannel, loginID string, userID uuid.UUID, record []byte, roles ...Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.bucket(ch)
	b.byLoginID[loginID] = TenantIdentity{UserID: userID, LoginID: loginID, TenantID: ch.TenantID, Roles: append([]Role(nil), roles...)}
	b.byUserID[userID] = loginID
	b.records[loginID] = append([]byte(nil), record...)
	b.roles[userID] = append([]Role(nil), roles...)
}

// SeedTenantRolesForTest writes ACTIVE roles for a tenant-local user
// id WITHOUT an ident row (test helper; NOT part of
// TenantIdentityStore): the auto-released provider population, whose
// grant has no ident row and is therefore invisible to the
// ident-keyed reads. Named as test state because production writes
// this row only through the auto-release transaction.
func (s *InMemoryTenantIdentityStore) SeedTenantRolesForTest(ch TenantChannel, userID uuid.UUID, roles ...Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bucket(ch).roles[userID] = append([]Role(nil), roles...)
}

// SeedAutoReleaseRows models the exact tuple auto-release wrote (test
// helper; NOT part of TenantIdentityStore): a tenant users row, a
// providers row (id → user_id) and an ACTIVE membership role. Used by
// VerifyAutoReleaseRows fixtures for the TKT-396 capability path.
func (s *InMemoryTenantIdentityStore) SeedAutoReleaseRows(ch TenantChannel, userID, providerID uuid.UUID, role Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.bucket(ch)
	b.autoUsers[userID] = struct{}{}
	b.autoProviders[providerID] = userID
	b.roles[userID] = []Role{role}
}

// EnsureIdentOnly implements TenantIdentOnlyWriter: it calls the shared
// ceremony core with IdentOnly set, so only the ident mapping is written
// and the auto-release grant is left intact.
func (s *InMemoryTenantIdentityStore) EnsureIdentOnly(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	req.IdentOnly = true
	return s.ensureIdentity(ctx, req, false)
}

// VerifyAutoReleaseRows implements AutoReleaseRowVerifier on the
// in-memory store: the exact (users, providers, memberships) tuple the
// capability claims must all still be present.
func (s *InMemoryTenantIdentityStore) VerifyAutoReleaseRows(_ context.Context, ch TenantChannel, userID, providerID uuid.UUID, membershipRole string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.bucket(ch)
	if _, ok := b.autoUsers[userID]; !ok {
		return false, nil
	}
	if linked, ok := b.autoProviders[providerID]; !ok || linked != userID {
		return false, nil
	}
	for _, r := range b.roles[userID] {
		if r == Role(membershipRole) {
			return true, nil
		}
	}
	return false, nil
}

// TenantRolesByUserID implements TenantRolesByUserIDStore: the
// ACTIVE roles for one tenant-local user id inside one channel, with
// NO ident-row requirement (the auto-released provider grant —
// tenant_provider_identity.go).
func (s *InMemoryTenantIdentityStore) TenantRolesByUserID(_ context.Context, ch TenantChannel, userID uuid.UUID) ([]Role, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return nil, ErrNoTenantChannel
	}
	if userID == uuid.Nil {
		return nil, ErrTenantIdentityNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return nil, nil
	}
	return append([]Role(nil), b.roles[userID]...), nil
}

// SeedTenantInvitation registers a tenant-bound invite row (test
// helper; NOT part of TenantIdentityStore).
func (s *InMemoryTenantIdentityStore) SeedTenantInvitation(ch TenantChannel, token string, row TenantInvitationRow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if row.ID == uuid.Nil {
		row.ID = s.mintID()
	}
	row.Channel = ch
	row.Token = token
	row.Email = NormalizeEmail(row.Email)
	s.bucket(ch).invites[token] = row
}

// SeedPendingAdminInvite registers a platform-global pending
// first-admin invite (test helper; NOT part of TenantIdentityStore).
func (s *InMemoryTenantIdentityStore) SeedPendingAdminInvite(token string, inv PendingAdminInvite) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if inv.ID == uuid.Nil {
		inv.ID = s.mintID()
	}
	inv.Token = token
	inv.Email = NormalizeEmail(inv.Email)
	s.pending[token] = inv
}

// IdentityCount reports how many identities exist in one channel
// (test helper). A cross-tenant test asserts 1 per channel and that
// the OTHER channel's count is untouched.
func (s *InMemoryTenantIdentityStore) IdentityCount(ch TenantChannel) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return 0
	}
	return len(b.byLoginID)
}

// PendingCount reports how many platform-global pending rows remain
// (test helper) — the accept branch must drive it to zero by
// DESTROYING the consumed row.
func (s *InMemoryTenantIdentityStore) PendingCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

// LookupIdentity implements TenantIdentityStore. The lookup is
// byte-exact on the tenant-local login identifier and confined to the
// channel's bucket.
func (s *InMemoryTenantIdentityStore) LookupIdentity(_ context.Context, ch TenantChannel, loginID string) (TenantIdentity, error) {

	if s == nil {
		return TenantIdentity{}, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return TenantIdentity{}, ErrNoTenantChannel
	}
	if loginID == "" {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	ident, ok := b.byLoginID[loginID]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	roles := b.roles[ident.UserID]
	if len(roles) == 0 {
		// An identity with no active grant has no tenancy to mint —
		// the same rule the shared path applies to a membership-less
		// subject (revoked/never-granted rows are invisible).
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	out := ident
	out.Roles = append([]Role(nil), roles...)
	return out, nil
}

// LookupIdentityByUserID implements TenantIdentityStore: the same read as
// LookupIdentity, entered by the derived user id rather than the login
// identifier. `ident.user_id` is UNIQUE per tenant, so exactly one
// identity can answer, and the tenancy gate is byte-identical to
// LookupIdentity's — an identity with no active grant is
// ErrTenantIdentityNotFound, indistinguishable from an unknown one.
func (s *InMemoryTenantIdentityStore) LookupIdentityByUserID(_ context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	if s == nil {
		return TenantIdentity{}, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return TenantIdentity{}, ErrNoTenantChannel
	}
	if userID == uuid.Nil {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	loginID, ok := b.byUserID[userID]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	roles := b.roles[userID]
	if len(roles) == 0 {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	return TenantIdentity{
		UserID:   userID,
		LoginID:  loginID,
		TenantID: ch.TenantID,
		Roles:    append([]Role(nil), roles...),
	}, nil
}

// GetTenantVerifier implements TenantVerifierReader: the verifier
// bytes for loginID inside the channel's bucket, copied across the
// boundary. Byte-exact, channel-confined, grant-agnostic by design:
// whether the bytes are SERVABLE is the resolve layer's tenancy gate,
// not this read (a ported row with no ceremony-minted grant is refused
// there — the TKT-101 orphan rule — so this seam needs no provenance
// predicate of its own).
func (s *InMemoryTenantIdentityStore) GetTenantVerifier(_ context.Context, ch TenantChannel, loginID string) ([]byte, error) {
	if s == nil {
		return nil, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return nil, ErrNoTenantChannel
	}
	if loginID == "" {
		return nil, ErrTenantIdentityNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return nil, ErrTenantIdentityNotFound
	}
	rec, ok := b.records[loginID]
	if !ok {
		return nil, ErrTenantIdentityNotFound
	}
	return append([]byte(nil), rec...), nil
}

// EnsureIdentity implements TenantIdentityStore: the idempotent
// per-tenant ceremony. The self-serve and tenant-bound paths keep the
// TKT-331i cross-identity refusal; only the B1 first-admin repeat accept
// opts in to resuming with a new OPAQUE envelope (TKT-316o).
func (s *InMemoryTenantIdentityStore) EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	return s.ensureIdentity(ctx, req, false)
}

// ensureIdentity is the ceremony core behind EnsureIdentity. resumeEstablished
// is true ONLY for the B1 first-admin repeat accept: an established identity
// whose OPAQUE record differs from the new invite's envelope is resumed
// (verifier kept, role re-asserted), never cloned or overwritten.
func (s *InMemoryTenantIdentityStore) ensureIdentity(_ context.Context, req TenantEnrollment, resumeEstablished bool) (TenantIdentity, bool, error) {
	if s == nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if req.Channel.IsZero() {
		return TenantIdentity{}, false, ErrNoTenantChannel
	}
	if req.UserID == uuid.Nil || req.LoginID == "" || len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes {
		return TenantIdentity{}, false, fmt.Errorf("%w: incomplete tenant enrollment", ErrEnrollmentInvalid)
	}
	if !req.Role.IsValid() || req.Role.IsB1Platform() {
		// Defense in depth, mirroring the TKT-102 invite path: a
		// ceremony must never mint a B1 or unknown role.
		return TenantIdentity{}, false, ErrEnrollmentDenied
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.bucket(req.Channel)

	// (1) Replay on the same login identifier: equal bytes converge,
	// different bytes are a clobber attempt.
	if existing, ok := b.byLoginID[req.LoginID]; ok {
		if subtle.ConstantTimeCompare(b.records[req.LoginID], req.Record) != 1 {
			return TenantIdentity{}, false, ErrEnrollmentDenied
		}
		roles := b.roles[existing.UserID]
		out := existing
		out.TenantID = req.Channel.TenantID
		out.Roles = append([]Role(nil), roles...)
		return out, false, nil
	}

	// (2) A re-run ceremony for the same human in the same tenant: the
	// derived user id already carries an identity, so converge onto it
	// and KEEP its login identifier (one identity, one credential).
	// Equal bytes are the resume case (a crashed ceremony re-presents
	// the same envelope); DIFFERENT bytes are a different subject
	// presenting the established (tenant, blind tag) identity — the
	// TKT-331i cross-identity refusal (ErrEmailAlreadyTaken): a
	// credential change for an established identity is the clobber
	// class, and per-tenant rotation/recovery is a separate surface
	// (ADR-025:119 N-credential UX, Deferred) that must not arrive
	// as a silent overwrite of a live credential.
	if established, ok := b.byUserID[req.UserID]; ok {
		recordMatches := subtle.ConstantTimeCompare(b.records[established], req.Record) == 1
		if !recordMatches && !resumeEstablished {
			return TenantIdentity{}, false, ErrEmailAlreadyTaken
		}
		roles := b.roles[req.UserID]
		if !recordMatches && !hasActiveRole(roles, req.Role) {
			// The new invite's envelope is not adopted; the established
			// identity must still hold the invited role in this tenant.
			return TenantIdentity{}, false, ErrEmailAlreadyTaken
		}
		out := TenantIdentity{
			UserID:   req.UserID,
			LoginID:  established,
			TenantID: req.Channel.TenantID,
			Roles:    append([]Role(nil), roles...),
		}
		return out, false, nil
	}

	// (3) Fresh materialization, ordered users → ident → memberships
	// (the TKT-102 step order: identity exists before the rows that
	// reference it).
	created := true
	b.byLoginID[req.LoginID] = TenantIdentity{UserID: req.UserID, LoginID: req.LoginID, TenantID: req.Channel.TenantID}
	b.byUserID[req.UserID] = req.LoginID
	b.records[req.LoginID] = append([]byte(nil), req.Record...)
	// TKT-396 verified capability: write ONLY the ident mapping. The
	// auto-release grant (c.independent) already lives in b.roles — do
	// NOT overwrite it with a consumer membership or add a party row.
	if !req.IdentOnly {
		b.roles[req.UserID] = []Role{req.Role}
		if req.DisplayName != "" {
			b.displayNam[req.UserID] = req.DisplayName
		}
	}
	roles := append([]Role(nil), b.roles[req.UserID]...)
	return TenantIdentity{
		UserID:   req.UserID,
		LoginID:  req.LoginID,
		TenantID: req.Channel.TenantID,
		Roles:    roles,
	}, created, nil
}

// AcceptTenantInvitation implements TenantIdentityStore: the
// tenant-bound branch, identity-then-consume in one step.
func (s *InMemoryTenantIdentityStore) AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if s == nil {
		return TenantIdentity{}, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	row, err := s.LookupTenantInvitation(ctx, ch, token)
	if err != nil {
		return TenantIdentity{}, err
	}
	if row.IsAccepted() {
		return TenantIdentity{}, ErrInvitationAlreadyAccepted
	}
	if row.IsExpired(now) {
		return TenantIdentity{}, ErrInvitationExpired
	}
	if row.Email != NormalizeEmail(reqEmail(req)) {
		return TenantIdentity{}, ErrInvitationNotFound
	}
	if !row.Role.IsValid() || row.Role.IsB1Platform() {
		// A tenant invite must never mint a B1 role: B1/ops identity
		// is provisioned by the B1 lane, not by a tenant invite
		// (the same defense-in-depth check the TKT-102 org path makes).
		return TenantIdentity{}, ErrInvitationNotFound
	}
	// The invite row's role is the authority — never a caller value.
	// TKT-102's rule ("roles never from the client") survives the
	// move to the tenant tables.
	req.Role = row.Role
	ident, _, err := s.EnsureIdentity(ctx, req)
	if err != nil {
		return TenantIdentity{}, err
	}
	s.MarkTenantInvitationAccepted(ch, token, ident.UserID, now)
	return ident, nil
}

// reqEmail is the bound email a TenantEnrollment presents. The email
// is not part of TenantEnrollment (no tenant table stores one), so the
// accept branch reads it from the ceremony's caller through this
// accessor-shaped helper — see the field comment on
// AcceptTenantInvitation's contract. Kept as a function so the "no
// email on tenant rows" property has exactly one place that knows an
// email exists at all.
func reqEmail(req TenantEnrollment) string { return req.BoundEmail }

// LookupTenantInvitation reads this tenant's invitations row for a
// token (test helper + the seam's internal step; NOT part of
// TenantIdentityStore — the atomic accept is).
func (s *InMemoryTenantIdentityStore) LookupTenantInvitation(_ context.Context, ch TenantChannel, token string) (TenantInvitationRow, error) {
	if s == nil {
		return TenantInvitationRow{}, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	if ch.IsZero() {
		return TenantInvitationRow{}, ErrNoTenantChannel
	}
	if token == "" {
		return TenantInvitationRow{}, ErrInvitationNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return TenantInvitationRow{}, ErrInvitationNotFound
	}
	row, ok := b.invites[token]
	if !ok {
		return TenantInvitationRow{}, ErrInvitationNotFound
	}
	return row, nil
}

// MarkTenantInvitationAccepted records the consume step of the
// tenant-bound accept branch (test helper; NOT part of
// TenantIdentityStore — the Bun implementation does it inside the
// accept transaction).
func (s *InMemoryTenantIdentityStore) MarkTenantInvitationAccepted(ch TenantChannel, token string, by uuid.UUID, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.bucket(ch).invites[token]
	if !ok {
		return
	}
	row.AcceptedAt = &at
	row.AcceptedBy = &by
	s.bucket(ch).invites[token] = row
}

// PeekPendingAdminInvite implements PendingAdminInviteStore.
func (s *InMemoryTenantIdentityStore) PeekPendingAdminInvite(_ context.Context, token string) (PendingAdminInvite, error) {
	if s == nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: no pending invite store", ErrTenancyUnavailable)
	}
	if token == "" {
		return PendingAdminInvite{}, ErrInvitationNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.pending[token]
	if !ok {
		return PendingAdminInvite{}, ErrInvitationNotFound
	}
	return row, nil
}

// ConsumePendingAdminInvite implements the destroy step of the B1
// first-admin branch: validate-and-DESTROY in one step.
//
// Split from AcceptPendingAdminInvite on purpose: the in-memory fake
// has no transaction to roll back, so the fake models the two steps
// separately (identity materialized, then row destroyed) while the Bun
// adapter runs both inside ONE transaction. The retry contract is the
// same either way, which is what the crash-safety argument rests on.
func (s *InMemoryTenantIdentityStore) ConsumePendingAdminInvite(ctx context.Context, token, email string, now time.Time) (PendingAdminInvite, error) {
	if s == nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: no pending invite store", ErrTenancyUnavailable)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.pending[token]
	if !ok {
		return PendingAdminInvite{}, ErrInvitationNotFound
	}
	if s.consumed[token] {
		return PendingAdminInvite{}, ErrInvitationAlreadyAccepted
	}
	if row.IsExpired(now) {
		return PendingAdminInvite{}, ErrInvitationExpired
	}
	// Same rule as the Bun store (TKT-318): blind index when the
	// row carries a tag, legacy EqualFold fallback when it does
	// not — a CLI-shaped row (email="") can only match via its tag.
	if !matchPendingInviteEmail(ctx, s.BlindIndex, row.Email, row.EmailLookup, email) {
		return PendingAdminInvite{}, ErrInvitationNotFound
	}
	// Consume AND destroy: the row leaves no trace (ADR-025:51).
	delete(s.pending, token)
	s.consumed[token] = true
	return row, nil
}

// AcceptPendingAdminInvite implements TenantIdentityStore: the B1
// first-admin branch — materialize the tenant-scoped identity, then
// consume AND destroy the platform-global pending row.
func (s *InMemoryTenantIdentityStore) AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if s == nil {
		return TenantIdentity{}, fmt.Errorf("%w: no tenant identity store", ErrTenancyUnavailable)
	}
	row, err := s.PeekPendingAdminInvite(ctx, token)
	if err != nil {
		return TenantIdentity{}, err
	}
	if s.consumed[token] {
		return TenantIdentity{}, ErrInvitationAlreadyAccepted
	}
	if row.IsExpired(now) {
		return TenantIdentity{}, ErrInvitationExpired
	}
	// Same rule as the Bun store (TKT-318): blind index when the
	// row carries a tag, legacy EqualFold fallback when it does
	// not — CLI-shaped rows (email="") match only via their tag.
	if !matchPendingInviteEmail(ctx, s.BlindIndex, row.Email, row.EmailLookup, reqEmail(req)) {
		return TenantIdentity{}, ErrInvitationNotFound
	}
	if !row.Role.IsValid() || row.Role.IsB1Platform() {
		// A B1-issued invite addresses a TENANT admin, never a B1
		// platform role: operator identity is provisioned by the B1
		// lane, not by an invite (ADR-025:25, :112).
		return TenantIdentity{}, ErrInvitationNotFound
	}
	if ch.IsZero() {
		return TenantIdentity{}, ErrNoTenantChannel
	}
	// The pending row's tenant slug is the addressed tenant; a channel
	// that resolves elsewhere is not the invitee's tenant.
	if ch.Slug != row.TenantSlug {
		return TenantIdentity{}, ErrInvitationNotFound
	}
	req.Role = row.Role
	// TKT-316o: a repeat first-admin invite for the same (email, tenant)
	// carries a new OPAQUE record. Resume the established identity with
	// its verifier kept; the invited role is re-asserted inside.
	ident, _, err := s.ensureIdentity(ctx, req, true)
	if err != nil {
		return TenantIdentity{}, err
	}
	if _, err := s.ConsumePendingAdminInvite(ctx, token, reqEmail(req), now); err != nil {
		return TenantIdentity{}, err
	}
	return ident, nil
}

// IdentityByUserIDForTest returns the identity a user id owns inside one
// channel (TEST HELPER, not part of TenantIdentityStore). Tests use it where
// the store has no key for what they hold — the tenant tables carry no email
// index by design (S1's pin), so a test that knows the derived identity id
// reads the row through here instead of an email lookup that must not exist.
func (s *InMemoryTenantIdentityStore) IdentityByUserIDForTest(ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	loginID, ok := b.byUserID[userID]
	if !ok {
		return TenantIdentity{}, ErrTenantIdentityNotFound
	}
	return TenantIdentity{
		UserID:   userID,
		LoginID:  loginID,
		TenantID: ch.TenantID,
		Roles:    append([]Role(nil), b.roles[userID]...),
	}, nil
}

// RevokeRoleForTest revokes an identity's grant inside one channel (the
// tenant-side twin of MembershipRepository.RevokeRole: the tenant
// memberships row's revoked_at is set). It is a TEST HELPER, not part
// of TenantIdentityStore — per-tenant offboard/erasure as a product
// surface (AC5) is S5's campaign plus TKT-103's status model, and until
// then revocation is exercised only from tests.
func (s *InMemoryTenantIdentityStore) RevokeRoleForTest(ch TenantChannel, userID uuid.UUID, role Role) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.bySchema[ch.ScopeKey()]
	if !ok {
		return ErrTenantIdentityNotFound
	}
	roles := b.roles[userID]
	for i, r := range roles {
		if r == role {
			b.roles[userID] = append(append([]Role(nil), roles[:i]...), roles[i+1:]...)
			return nil
		}
	}
	return ErrTenantIdentityNotFound
}

// CreatePendingAdminInvite implements PendingAdminInviteStore (the
// B1 provisioning/sales door).
func (s *InMemoryTenantIdentityStore) CreatePendingAdminInvite(_ context.Context, inv PendingAdminInvite) (PendingAdminInvite, error) {
	if s == nil {
		return PendingAdminInvite{}, fmt.Errorf("%w: no pending invite store", ErrTenancyUnavailable)
	}
	if inv.Email == "" || inv.Token == "" || inv.TenantSlug == "" {
		return PendingAdminInvite{}, fmt.Errorf("%w: pending invite needs a tenant slug, bound email and token", ErrEnrollmentInvalid)
	}
	if !inv.Role.IsValid() || inv.Role.IsB1Platform() {
		// Mirrors the Bun adapter: the row addresses a TENANT admin
		// seat, never a B1 platform role (operator identity is
		// provisioned by the B1 lane, not by an invite).
		return PendingAdminInvite{}, fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
	}
	inv.Email = NormalizeEmail(inv.Email)
	if inv.ID == uuid.Nil {
		inv.ID = s.mintID()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.pending[inv.Token]; exists {
		return PendingAdminInvite{}, ErrInvitationAlreadyAccepted
	}
	s.pending[inv.Token] = inv
	return inv, nil
}

// Compile-time conformance: the hermetic store satisfies both S2 seams
// plus the S3b channel-scoped verifier-read seam.
var (
	_ TenantIdentityStore     = (*InMemoryTenantIdentityStore)(nil)
	_ PendingAdminInviteStore = (*InMemoryTenantIdentityStore)(nil)
	_ TenantVerifierReader    = (*InMemoryTenantIdentityStore)(nil)
)
