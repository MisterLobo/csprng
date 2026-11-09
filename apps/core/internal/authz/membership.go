package authz

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Membership / role repository — the data-access seam between the
// authz contract and the storage layer.
//
// Scope of this file (TKT-052 step 3):
//   - Go structs for User, TenantMembership, RoleAssignment, Invitation
//     that the application boundary (handlers, middleware, the
//     claims → roles lookup) consumes.
//   - MembershipRepository interface that abstracts the storage layer
//     so the authz package does not depend on Bun or pgx.
//   - InMemoryMembershipRepository — a Go-map-backed implementation
//     for tests and (transiently) for code paths that need a
//     membership lookup without a live DB.
//   - RecordingMembershipRepository — a small test stub that records
//     every call for the live-DB slice; the SQL-backed
//     implementation is a follow-up slice (TKT-052 step 4 + 5 wiring
//     per the ticket's Risks and Decision log).
//
// Why this lives in internal/authz, not internal/models: the
// repository is the contract the authz package's downstream callers
// consume (TenantContextFrom / RequireRole / Permission resolve
// through the repo when the JWT claim doesn't already carry the
// role). Keeping it here means the authz package is self-contained:
// tests can build a populated InMemoryMembershipRepository without
// touching the models package, and the live-DB impl in the
// follow-up slice can sit alongside without changing the interface
// callers depend on.
//
// Why the membership tables are GLOBAL (in public), not
// per-tenant: per rbac-rls.md §2.2, a user can hold different
// roles in different tenants (Alice is Org Admin in Tenant A but
// Independent Provider in Tenant B). A membership row is a fact
// about the user, not about a single tenant, and the row cannot
// meaningfully live inside two tenant schemas. Therefore the
// tables are in `public` and the row carries the tenant id as a
// UUID column. This is NOT a violation of rbac-rls.md §3.1's "no
// tenant_id column" rule: that rule applies to TENANT-SCOPED
// tables (bookings, sessions, providers, consumers, org_settings),
// which are owned by one tenant (its schema is the boundary).
// Membership / role tables are GLOBAL: they cross tenant boundaries
// by design. The TKT-052 Decision log records this distinction
// so a future reviewer is not confused.

// User is the platform-wide identity row from public.users. The
// type mirrors the authz-facing surface: we do not expose the
// Bun-specific fields here; the repository implementation owns
// the Bun ↔ User translation.
//
// Phase 1 has the core minter own the user id (the JWT `sub`);
// the row exists so membership FKs and audit logging have a
// stable home. Phase 2 (Keycloak) will populate this row on first
// login.
// Slice 0 anchor reconciliation (TKT-141): DisplayName was removed
// here, not remapped. There is no tenant profile table yet (S1
// builds it), so remapping would point at a home that does not
// exist; and the anchor guard forbids profile columns on
// public.users, so DisplayName has no read source left. Keeping a
// permanently-empty field would lie to consumers — deletion is the
// honest shape until S1 lands the tenant-side home.
type User struct {
	ID             uuid.UUID
	Email          string
	EmailLookup    string // TKT-127 blind index tag (HMAC of the folded email); "" pre-dual-write
	EncryptedEmail string // TKT-128 L3 AES-GCM ciphertext; "" pre-dual-write
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// TenantMembership is the per-(user, tenant) role assignment row
// from public.memberships. The struct is keyed by (UserID, TenantID)
// in the canonical read path; the Role field carries one of the
// seven authz.Role values (a user can hold multiple memberships in
// the same tenant, but the application typically groups them per
// tenant into a single roles list before consulting the matrix —
// see EffectiveRolesForTenant).
type TenantMembership struct {
	UserID    uuid.UUID
	TenantID  uuid.UUID
	Role      Role
	GrantedAt time.Time
	GrantedBy *uuid.UUID
	RevokedAt *time.Time
	RevokedBy *uuid.UUID
}

// IsActive reports whether the membership row is currently
// active (revoked_at is nil). The repository's read paths filter
// on this so a revoked membership is invisible to RequireRole.
func (m TenantMembership) IsActive() bool {
	return m.RevokedAt == nil
}

// RoleAssignment is the lightweight (TenantID, Role) pair used by
// callers that don't need the granted/revoked audit fields. It is
// the return type of EffectiveRolesForTenant and the building
// block of the B1-gated Roles-on-claim expansion.
type RoleAssignment struct {
	TenantID uuid.UUID
	Role     Role
}

// B1Admin is the public.b1_admins row. One row per B1 platform
// admin; revoked_at NULL = active. The authz.RequireRole for
// RoleB1PlatformAdmin consults this row when the JWT claim's
// roles[] is empty.
type B1Admin struct {
	UserID    uuid.UUID
	GrantedAt time.Time
	GrantedBy *uuid.UUID
	RevokedAt *time.Time
	RevokedBy *uuid.UUID
}

// IsActive reports whether the B1 admin row is currently active.
func (a B1Admin) IsActive() bool {
	return a.RevokedAt == nil
}

// Invitation is the public.invitations row. The accept flow
// (TKT-049) consumes the token, creates a TenantMembership, and
// marks accepted_at.
type Invitation struct {
	ID             uuid.UUID
	TenantID       uuid.UUID
	Email          string
	EmailLookup    string // TKT-127 blind index tag (HMAC of the folded email); "" pre-dual-write
	EncryptedEmail string // TKT-128 L3 AES-GCM ciphertext; "" pre-dual-write
	Role           Role
	Token          string
	ExpiresAt      time.Time
	AcceptedAt     *time.Time
	AcceptedBy     *uuid.UUID
	CreatedBy      *uuid.UUID
	CreatedAt      time.Time
}

// IsAccepted reports whether the invitation has been consumed.
func (i Invitation) IsAccepted() bool {
	return i.AcceptedAt != nil
}

// IsExpired reports whether the invitation has expired. now is
// injected so tests can pin the clock.
func (i Invitation) IsExpired(now time.Time) bool {
	return !now.Before(i.ExpiresAt)
}

// Repository errors. Callers use errors.Is to distinguish reasons;
// the typed surface is stable so the authz.RequireRole / claims
// layer can map each reason onto a 4xx code without leaking
// database errors.
var (
	// ErrMembershipNotFound is returned when GetMembership is asked
	// for a (user, tenant, role) tuple that does not exist or is
	// already revoked. We collapse "not found" and "revoked" into a
	// single typed error because the consumer-facing answer is the
	// same: "this user does not currently hold this role in this
	// tenant" — and revealing which one applied would let an
	// attacker probe the membership table.
	ErrMembershipNotFound = errors.New("authz: membership not found")

	// ErrInvitationNotFound is returned when AcceptInvitation is
	// called with a token that does not exist.
	ErrInvitationNotFound = errors.New("authz: invitation not found")

	// ErrInvitationAlreadyAccepted is returned when AcceptInvitation
	// is called with a token that has already been consumed. Same
	// rationale as ErrMembershipNotFound: collapse the "double
	// accept" path into a single typed error so the audit log does
	// not reveal which rows exist.
	ErrInvitationAlreadyAccepted = errors.New("authz: invitation already accepted")

	// ErrInvitationExpired is returned when AcceptInvitation is
	// called on a token whose expires_at is in the past.
	ErrInvitationExpired = errors.New("authz: invitation expired")

	// ErrInvalidRole is returned by repository methods when the
	// caller supplies a role outside authz.Role's seven-value set.
	// The repository's interface is role-typed so the only way to
	// reach this branch is to bypass authz.ParseRole; the typed
	// error is the safety net.
	ErrInvalidRole = errors.New("authz: role not in matrix")
)

// MembershipRepository is the storage-agnostic seam the authz
// package and its consumers depend on. The interface is
// deliberately small (eight methods) so the live-DB implementation
// in the follow-up slice can be swapped in without changing
// call sites, and so the InMemoryMembershipRepository used by
// tests stays trivial to populate.
//
// Method ordering follows the lifecycle of a membership: read
// (GetMemberships, GetMembership) before write (AssignRole,
// RevokeRole, IsB1Admin), then invitation create + accept, then the
// email-identity lookup that bridges form-identified subjects to
// platform UUIDs (TKT-100).
//
// All methods take a context.Context for cancellation and tracing.
// All methods are safe for concurrent use; the InMemory impl uses
// a mutex; the live-DB impl will rely on the connection pool's
// own concurrency.
type MembershipRepository interface {
	// GetMemberships returns every ACTIVE membership for the user
	// across all tenants (revoked rows are filtered out). The
	// result is a snapshot — subsequent mutations are not visible
	// to the caller without a re-read.
	GetMemberships(ctx context.Context, userID uuid.UUID) ([]TenantMembership, error)

	// GetMembership returns a single (user, tenant, role)
	// membership. Returns ErrMembershipNotFound if the tuple does
	// not exist OR is revoked.
	GetMembership(ctx context.Context, userID, tenantID uuid.UUID, role Role) (TenantMembership, error)

	// AssignRole is idempotent: a second call with the same
	// (user, tenant, role) is a no-op (and clears any prior
	// revoked_at — see the TKT-052 Decision log entry
	// "OnConflict semantics for role re-grant"). Returns
	// ErrInvalidRole if role is not in the matrix.
	AssignRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error

	// RevokeRole marks the (user, tenant, role) membership as
	// revoked. Idempotent: a second call on an already-revoked
	// row is a no-op. Returns ErrMembershipNotFound if the row
	// does not exist at all.
	RevokeRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error

	// IsB1Admin reports whether the user has an active
	// public.b1_admins row. The check is the canonical
	// "is this user a B1 platform admin" gate; the
	// claims-fallback in authz.RequireRole consults this when
	// the JWT roles[] is empty.
	IsB1Admin(ctx context.Context, userID uuid.UUID) (bool, error)

	// CreateInvitation persists a new pending invitation and
	// returns the (possibly auto-populated) row. The implementation
	// MUST generate a fresh UUID for the row and a
	// cryptographically-random token when the caller leaves them
	// blank; callers supply email, role, tenant, and expires_at.
	// Returning the populated Invitation lets the caller read
	// the auto-generated fields without a separate lookup.
	CreateInvitation(ctx context.Context, inv Invitation) (Invitation, error)

	// AcceptInvitation consumes the token: verifies it exists,
	// is unaccepted, and is not expired; creates a
	// TenantMembership; marks accepted_at. Returns the new
	// TenantMembership on success. Idempotency: a second call
	// with the same token returns ErrInvitationAlreadyAccepted.
	AcceptInvitation(ctx context.Context, token string, acceptingUserID uuid.UUID) (TenantMembership, error)

	// LookupUserIDByEmail resolves a human-presented email to the
	// platform user UUID (TKT-100: web forms identify by email
	// while tokens/memberships are UUID-keyed). The input may
	// carry any case or surrounding whitespace — implementations
	// MUST apply the NormalizeEmail fold (lowercase + trim) so
	// both backends agree, and the comparison MUST be
	// case-insensitive so legacy mixed-case users rows resolve.
	// Returns ErrUserNotFound when no row matches (callers map it
	// onto the dummy path — never onto the wire, so no email
	// oracle exists). Zero-or-multiple matches deny: multiple
	// rows for one folded email is corrupt data and fails closed
	// with a non-NotFound error (never served, never guessed).
	LookupUserIDByEmail(ctx context.Context, email string) (uuid.UUID, error)
}

// EffectiveRolesForTenant is a convenience that filters a user's
// memberships to one tenant and returns the active roles. It is
// the canonical "what roles does this user hold in this tenant"
// answer and the building block for the claims → roles expansion
// in the B1 fallback path.
//
// The function is defined here (rather than in context.go) because
// it operates on the repository's data, not on the request
// context's TenantContext — keeping the file split helps tests
// cover the repository logic without spinning up a request
// context.
func EffectiveRolesForTenant(memberships []TenantMembership, tenantID uuid.UUID) []Role {
	if len(memberships) == 0 {
		return nil
	}
	out := make([]Role, 0, len(memberships))
	for _, m := range memberships {
		if m.TenantID != tenantID {
			continue
		}
		if !m.IsActive() {
			continue
		}
		out = append(out, m.Role)
	}
	if len(out) == 0 {
		return nil
	}
	// Stable order so two calls with the same data return the same
	// slice. Tests rely on this for determinism.
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ---------------------------------------------------------------------
// InMemoryMembershipRepository — Go-map-backed implementation for
// tests and (transiently) for code paths that need a membership
// lookup without a live DB. The follow-up slice (TKT-052 step 4
// + 5 wiring per the ticket) replaces this with a SQL-backed
// implementation; the interface is the contract that the SQL
// implementation must satisfy.
// ---------------------------------------------------------------------

// InMemoryMembershipRepository is a goroutine-safe, in-memory
// MembershipRepository. It is the canonical test fixture: every
// test in this package that needs membership state builds one
// with a known seed and asserts on the public methods.
//
// Concurrency: a single sync.Mutex guards every map. The
// repository is not on a hot production path; the simpler
// lock-is-fine choice keeps the test fixture tiny.
type InMemoryMembershipRepository struct {
	mu sync.Mutex

	// users keys by UserID. Used only for the IsB1Admin / accept
	// flows that surface User rows; the read methods do not
	// consult this map directly.
	users map[uuid.UUID]User

	// memberships keys by (UserID, TenantID, Role). The slice is
	// what GetMemberships returns; the lookup map is for O(1) read
	// of a specific (user, tenant, role) tuple.
	memberships    map[membershipKey]TenantMembership
	membershipsAll []TenantMembership // preserves insertion order for tests

	// b1admins keys by UserID. One row per B1 platform admin.
	b1admins map[uuid.UUID]B1Admin

	// usersByEmail is the TKT-100 email→UUID index over seeded
	// user rows, keyed by NormalizeEmail(email). Invitation and
	// membership flows never consult it — only
	// LookupUserIDByEmail does. A folded email claimed by two
	// distinct user IDs moves to ambiguousEmails and resolves to
	// a fail-closed error (never served, never guessed).
	usersByEmail map[string]uuid.UUID

	// ambiguousEmails holds folded emails claimed by more than
	// one seeded user ID. Lookups deny (fail-closed) rather than
	// picking a row.
	ambiguousEmails map[string]struct{}

	// usersByLookup is the TKT-127 blind-index→UUID index over
	// seeded tags (HMAC of the folded email), consulted ONLY by
	// LookupUserIDByBlindIndex on the phase-4 read-switch path.
	// Populated by SeedUserLookup (the hermetic stand-in for the
	// production public.users.email_lookup column, which the
	// enrollment dual-write and the backfill CLI fill). Same
	// ambiguity discipline as the email index: a tag claimed by
	// two IDs moves to ambiguousLookups and denies fail-closed.
	usersByLookup map[string]uuid.UUID

	// ambiguousLookups holds blind-index tags claimed by more
	// than one seeded user ID.
	ambiguousLookups map[string]struct{}

	// invitations keys by Token. token → invitation; the
	// UNIQUE-on-token constraint in the migration maps to
	// "exactly one invitation per token" in the in-memory form.
	invitations map[string]Invitation

	// TenantIdent is the OPTIONAL tenant-channel identity capability
	// (TKT-141 S2). The channeled exchange path type-asserts the
	// repository to TenantIdentityStore, so the in-memory repository
	// carries the seam by delegation and tests wire the same store the
	// enrollment ceremony writes. A nil delegate fails the channel path
	// CLOSED (ErrTenancyUnavailable) — never a fall-back to the shared
	// rows above, which is the disclosure + dual-authority class
	// ADR-025:111/:35 forbid.
	TenantIdent TenantIdentityStore

	// BlindIndex is the hermetic stand-in for the production Transit
	// capability the email start point needs (TKT-202). A field, not a
	// constructor argument, so this repository and
	// BunMembershipRepository present the identical BlindIndexProvider
	// surface and no call site has to know which it holds. Nil means
	// "cannot HMAC": the email start point then fails CLOSED rather than
	// degrading to a plaintext email lookup, which would defeat the
	// cutover CSPRNG_PII_READ_SWITCH declares.
	BlindIndex BlindIndexer
}

// LookupIdentityByUserID delegates the email-start-point identity read
// to the injected tenant store (TKT-202), mirroring GetTenantVerifier
// above including its no-fallback rule. Tests wire the same store the
// ceremony writes, so the delegation is exercised for real rather than
// stubbed.
func (r *InMemoryMembershipRepository) LookupIdentityByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.LookupIdentityByUserID(ctx, ch, userID)
}

// TenantRolesByUserID implements TenantRolesByUserIDStore by
// delegation to the injected tenant store, when that store carries
// the capability. A delegate without it fails CLOSED
// (ErrTenancyUnavailable) — the provider-identity fallback then
// reports ok=false and the mint keeps today's behaviour, never a
// degraded read.
func (r *InMemoryMembershipRepository) TenantRolesByUserID(ctx context.Context, ch TenantChannel, userID uuid.UUID) ([]Role, error) {
	if r == nil || r.TenantIdent == nil {
		return nil, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	store, ok := r.TenantIdent.(TenantRolesByUserIDStore)
	if !ok || store == nil {
		return nil, fmt.Errorf("%w: repository lacks tenant roles read", ErrTenancyUnavailable)
	}
	return store.TenantRolesByUserID(ctx, ch, userID)
}

// BlindIndexer implements BlindIndexProvider. Nil is returned as nil
// rather than as a stub, so a caller that forgets to wire the capability
// fails closed instead of resolving nothing and looking like a miss.
func (r *InMemoryMembershipRepository) BlindIndexer() BlindIndexer {
	if r == nil {
		return nil
	}
	return r.BlindIndex
}

// LookupIdentity delegates the tenant-channel identity lookup (TKT-141
// S2). See the TenantIdent field comment for the no-fallback rule.
func (r *InMemoryMembershipRepository) LookupIdentity(ctx context.Context, ch TenantChannel, loginID string) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.LookupIdentity(ctx, ch, loginID)
}

// EnsureIdentity delegates the tenant ceremony.
func (r *InMemoryMembershipRepository) EnsureIdentity(ctx context.Context, req TenantEnrollment) (TenantIdentity, bool, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, false, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.EnsureIdentity(ctx, req)
}

// AcceptTenantInvitation delegates the tenant-bound accept branch.
func (r *InMemoryMembershipRepository) AcceptTenantInvitation(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.AcceptTenantInvitation(ctx, ch, token, req, now)
}

// AcceptPendingAdminInvite delegates the B1 first-admin accept branch.
func (r *InMemoryMembershipRepository) AcceptPendingAdminInvite(ctx context.Context, ch TenantChannel, token string, req TenantEnrollment, now time.Time) (TenantIdentity, error) {
	if r == nil || r.TenantIdent == nil {
		return TenantIdentity{}, fmt.Errorf("%w: repository has no tenant identity store", ErrTenancyUnavailable)
	}
	return r.TenantIdent.AcceptPendingAdminInvite(ctx, ch, token, req, now)
}

// GetTenantVerifier delegates the channel-scoped verifier read
// (TKT-141 S3b) to the injected tenant store. A nil delegate fails
// closed (loud), mirroring the TenantIdentityStore precedent above: a
// missing capability is misconfiguration, never a reason to fall back
// to the shared store. The delegate is reached through the narrow
// TenantVerifierReader assertion (the pii.go optional-capability
// pattern) so a future TenantIdentityStore implementation without the
// read seam fails here rather than serving the wrong regime.
func (r *InMemoryMembershipRepository) GetTenantVerifier(ctx context.Context, ch TenantChannel, loginID string) ([]byte, error) {
	if r == nil || r.TenantIdent == nil {
		return nil, fmt.Errorf("%w: repository has no tenant verifier store", ErrTenancyUnavailable)
	}
	reader, ok := r.TenantIdent.(TenantVerifierReader)
	if !ok || reader == nil {
		return nil, fmt.Errorf("%w: tenant identity store lacks the verifier read", ErrTenancyUnavailable)
	}
	return reader.GetTenantVerifier(ctx, ch, loginID)
}

// membershipKey is the composite (user, tenant, role) used to
// index memberships in the in-memory repo. Stringified via
// fmt.Sprintf so the map is a normal Go map (uuid.UUID alone
// wouldn't be comparable as a struct field for the role string).
type membershipKey struct {
	UserID   uuid.UUID
	TenantID uuid.UUID
	Role     Role
}

// String returns the canonical "user/tenant/role" composite key
// used in error messages and log lines. Stable across runs.
func (k membershipKey) String() string {
	return fmt.Sprintf("%s/%s/%s", k.UserID, k.TenantID, k.Role)
}

// NewInMemoryMembershipRepository returns an empty in-memory
// repository. Tests typically seed it via AssignRole, IsB1Admin
// (set via SeedB1Admin), or CreateInvitation.
func NewInMemoryMembershipRepository() *InMemoryMembershipRepository {
	return &InMemoryMembershipRepository{
		users:            make(map[uuid.UUID]User),
		memberships:      make(map[membershipKey]TenantMembership),
		b1admins:         make(map[uuid.UUID]B1Admin),
		invitations:      make(map[string]Invitation),
		usersByEmail:     make(map[string]uuid.UUID),
		ambiguousEmails:  make(map[string]struct{}),
		usersByLookup:    make(map[string]uuid.UUID),
		ambiguousLookups: make(map[string]struct{}),
	}
}

// SeedUser inserts a user row without going through any of the
// membership methods. The repository is read-only on the user
// table at this slice's boundary — Phase 1 has the core minter own
// user creation — so the test fixture needs an explicit seed to
// keep the membership FK satisfied at the in-memory level. (The
// production SQL implementation will use ON CONFLICT DO NOTHING on
// the user_id FK at accept time, so the seed step is a test-only
// convenience.)
//
// The seed also maintains the TKT-100 email→UUID index under the
// NormalizeEmail fold, mirroring the production UNIQUE index on
// users(email): a folded email claimed by two distinct IDs is
// recorded ambiguous and LookupUserIDByEmail denies it
// fail-closed.
func (r *InMemoryMembershipRepository) SeedUser(u User) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[u.ID] = u
	email := NormalizeEmail(u.Email)
	if email == "" {
		return
	}
	if _, bad := r.ambiguousEmails[email]; bad {
		return
	}
	if existing, ok := r.usersByEmail[email]; ok && existing != u.ID {
		delete(r.usersByEmail, email)
		r.ambiguousEmails[email] = struct{}{}
		return
	}
	r.usersByEmail[email] = u.ID
}

// LookupUserIDByEmail resolves the folded email to the seeded user
// UUID, or ErrUserNotFound. An ambiguous fold (two IDs, one email)
// denies with a fail-closed non-NotFound error — callers map it
// onto unavailable, never onto the dummy path, so corrupt data
// cannot masquerade as "unknown user".
func (r *InMemoryMembershipRepository) LookupUserIDByEmail(_ context.Context, email string) (uuid.UUID, error) {
	normalized := NormalizeEmail(email)
	if normalized == "" {
		return uuid.Nil, ErrUserNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, bad := r.ambiguousEmails[normalized]; bad {
		return uuid.Nil, fmt.Errorf("authz: multiple users share one email")
	}
	uid, ok := r.usersByEmail[normalized]
	if !ok || uid == uuid.Nil {
		return uuid.Nil, ErrUserNotFound
	}
	return uid, nil
}

// SeedUserLookup indexes tag → userID for the phase-4
// blind-index read path (hermetic stand-in for the production
// public.users.email_lookup column; see the usersByLookup field
// doc). Empty tags are ignored (pre-dual-write rows carry none).
// A tag claimed by two distinct IDs is recorded ambiguous and
// LookupUserIDByBlindIndex denies it fail-closed.
func (r *InMemoryMembershipRepository) SeedUserLookup(userID uuid.UUID, tag string) {
	if tag == "" || userID == uuid.Nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.usersByLookup == nil {
		r.usersByLookup = make(map[string]uuid.UUID)
		r.ambiguousLookups = make(map[string]struct{})
	}
	if _, bad := r.ambiguousLookups[tag]; bad {
		return
	}
	if existing, ok := r.usersByLookup[tag]; ok && existing != userID {
		delete(r.usersByLookup, tag)
		r.ambiguousLookups[tag] = struct{}{}
		return
	}
	r.usersByLookup[tag] = userID
}

// LookupUserIDByBlindIndex resolves the blind-index tag to the
// seeded user UUID, or ErrUserNotFound. It is the phase-4
// read-switch counterpart of LookupUserIDByEmail: the caller
// (ResolveRecordBlindIndex) computed the tag server-side via
// Transit, so no email — folded or otherwise — crosses this
// boundary. An ambiguous tag (two IDs, one tag — corrupt data)
// denies with a fail-closed non-NotFound error: callers map it
// onto unavailable, never onto the dummy path, so corrupt data
// cannot masquerade as "unknown user".
func (r *InMemoryMembershipRepository) LookupUserIDByBlindIndex(_ context.Context, tag string) (uuid.UUID, error) {
	if tag == "" {
		return uuid.Nil, ErrUserNotFound
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, bad := r.ambiguousLookups[tag]; bad {
		return uuid.Nil, fmt.Errorf("authz: multiple users share one blind index")
	}
	uid, ok := r.usersByLookup[tag]
	if !ok || uid == uuid.Nil {
		return uuid.Nil, ErrUserNotFound
	}
	return uid, nil
}

// SeedB1Admin inserts or replaces a B1 admin row. The test
// fixture's primary use is the IsB1Admin happy / deny path.
func (r *InMemoryMembershipRepository) SeedB1Admin(a B1Admin) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.b1admins[a.UserID] = a
}

// GetMemberships returns every active membership for userID. The
// result is sorted by (TenantID, Role) for determinism.
func (r *InMemoryMembershipRepository) GetMemberships(_ context.Context, userID uuid.UUID) ([]TenantMembership, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	out := make([]TenantMembership, 0)
	for k, m := range r.memberships {
		if k.UserID != userID {
			continue
		}
		if !m.IsActive() {
			continue
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TenantID != out[j].TenantID {
			return out[i].TenantID.String() < out[j].TenantID.String()
		}
		return out[i].Role < out[j].Role
	})
	return out, nil
}

// GetMembership returns a single (user, tenant, role) membership.
// Returns ErrMembershipNotFound if the tuple does not exist or is
// revoked.
func (r *InMemoryMembershipRepository) GetMembership(_ context.Context, userID, tenantID uuid.UUID, role Role) (TenantMembership, error) {
	if !role.IsValid() {
		return TenantMembership{}, fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	m, ok := r.memberships[membershipKey{UserID: userID, TenantID: tenantID, Role: role}]
	if !ok {
		return TenantMembership{}, ErrMembershipNotFound
	}
	if !m.IsActive() {
		// Collapsed into the not-found case so the consumer-facing
		// error is stable and the audit log does not reveal which
		// rows exist.
		return TenantMembership{}, ErrMembershipNotFound
	}
	return m, nil
}

// AssignRole upserts the (user, tenant, role) tuple. If a prior
// row exists with revoked_at set, the new row clears it (the v1
// "re-grant clears prior revocation" rule recorded in the
// TKT-052 Decision log).
func (r *InMemoryMembershipRepository) AssignRole(_ context.Context, userID, tenantID uuid.UUID, role Role) error {
	if !role.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now().UTC()
	k := membershipKey{UserID: userID, TenantID: tenantID, Role: role}
	existing, ok := r.memberships[k]
	if !ok {
		// Fresh insert.
		r.memberships[k] = TenantMembership{
			UserID:    userID,
			TenantID:  tenantID,
			Role:      role,
			GrantedAt: now,
		}
		r.membershipsAll = append(r.membershipsAll, r.memberships[k])
		return nil
	}
	// Existing row: re-issuing a grant clears any prior
	// revocation. The granted_at is left intact; the audit trail
	// remains in the row (revoked_at is overwritten, but granted_at
	// preserves the original grant moment).
	existing.RevokedAt = nil
	existing.RevokedBy = nil
	r.memberships[k] = existing
	// Mirror into the slice so GetMemberships still returns the
	// updated row.
	for i, m := range r.membershipsAll {
		if m.UserID == userID && m.TenantID == tenantID && m.Role == role {
			r.membershipsAll[i] = existing
			break
		}
	}
	return nil
}

// RevokeRole sets revoked_at on the (user, tenant, role) tuple.
// Idempotent: a second call is a no-op. Returns
// ErrMembershipNotFound if the row does not exist.
func (r *InMemoryMembershipRepository) RevokeRole(_ context.Context, userID, tenantID uuid.UUID, role Role) error {
	if !role.IsValid() {
		return fmt.Errorf("%w: %q", ErrInvalidRole, string(role))
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	k := membershipKey{UserID: userID, TenantID: tenantID, Role: role}
	existing, ok := r.memberships[k]
	if !ok {
		return ErrMembershipNotFound
	}
	if !existing.IsActive() {
		// Already revoked — idempotent no-op.
		return nil
	}
	now := time.Now().UTC()
	existing.RevokedAt = &now
	r.memberships[k] = existing
	for i, m := range r.membershipsAll {
		if m.UserID == userID && m.TenantID == tenantID && m.Role == role {
			r.membershipsAll[i] = existing
			break
		}
	}
	return nil
}

// IsB1Admin reports whether the user has an active b1_admins row.
func (r *InMemoryMembershipRepository) IsB1Admin(_ context.Context, userID uuid.UUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	a, ok := r.b1admins[userID]
	if !ok {
		return false, nil
	}
	return a.IsActive(), nil
}

// CreateInvitation persists a new pending invitation. The
// implementation generates the UUID and the cryptographic token
// if the caller left them blank; otherwise it uses what the
// caller supplied. The caller is responsible for email, role,
// tenant, and expires_at.
//
// Returns the (possibly auto-populated) Invitation on success so
// callers can read the generated ID / token / created_at without
// having to know which fields were auto-populated.
func (r *InMemoryMembershipRepository) CreateInvitation(_ context.Context, inv Invitation) (Invitation, error) {
	if !inv.Role.IsValid() {
		return inv, fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	// Reject duplicate token: the SQL migration enforces UNIQUE on
	// the token column.
	if inv.Token != "" {
		if _, exists := r.invitations[inv.Token]; exists {
			return inv, fmt.Errorf("authz: invitation token already exists")
		}
	}
	if inv.ID == uuid.Nil {
		inv.ID = uuid.New()
	}
	if inv.Token == "" {
		tok, err := newInvitationToken()
		if err != nil {
			return inv, fmt.Errorf("authz: generate token: %w", err)
		}
		inv.Token = tok
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = time.Now().UTC()
	}
	r.invitations[inv.Token] = inv
	return inv, nil
}

// AcceptInvitation consumes a token: verifies it exists, is
// unaccepted, and is not expired; creates a TenantMembership; and
// marks accepted_at. Idempotency: a second call with the same
// token returns ErrInvitationAlreadyAccepted (the membership row
// is NOT created twice).
func (r *InMemoryMembershipRepository) AcceptInvitation(_ context.Context, token string, acceptingUserID uuid.UUID) (TenantMembership, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	inv, ok := r.invitations[token]
	if !ok {
		return TenantMembership{}, ErrInvitationNotFound
	}
	if inv.IsAccepted() {
		return TenantMembership{}, ErrInvitationAlreadyAccepted
	}
	if inv.IsExpired(time.Now().UTC()) {
		return TenantMembership{}, ErrInvitationExpired
	}
	if !inv.Role.IsValid() {
		// Defensive: the migration's CHECK constraint should have
		// rejected this at insert time, but the in-memory fixture
		// has no SQL to enforce it. We mirror the constraint here
		// so a corrupted in-memory row still produces a typed
		// error.
		return TenantMembership{}, fmt.Errorf("%w: %q", ErrInvalidRole, string(inv.Role))
	}

	// Create the membership (idempotent on the (user, tenant, role)
	// composite — if a row already exists, leave it; the audit
	// trail records the invitation as the source).
	k := membershipKey{UserID: acceptingUserID, TenantID: inv.TenantID, Role: inv.Role}
	now := time.Now().UTC()
	m := TenantMembership{
		UserID:    acceptingUserID,
		TenantID:  inv.TenantID,
		Role:      inv.Role,
		GrantedAt: now,
	}
	if existing, ok := r.memberships[k]; ok {
		// Re-grant clears any prior revocation; the granted_at is
		// left as the original so the audit trail is preserved.
		existing.RevokedAt = nil
		existing.RevokedBy = nil
		r.memberships[k] = existing
		for i, mm := range r.membershipsAll {
			if mm.UserID == acceptingUserID && mm.TenantID == inv.TenantID && mm.Role == inv.Role {
				r.membershipsAll[i] = existing
				break
			}
		}
		m = existing
	} else {
		r.memberships[k] = m
		r.membershipsAll = append(r.membershipsAll, m)
	}

	// Mark the invitation accepted.
	inv.AcceptedAt = &now
	inv.AcceptedBy = &acceptingUserID
	r.invitations[token] = inv

	return m, nil
}

// ---------------------------------------------------------------------
// RecordingMembershipRepository — test stub that wraps another
// repository and records every call. Used by the live-DB slice
// (Step 4 + 5) to assert the SQL-backed implementation gets the
// right calls in the right order. For this slice it is a small
// pass-through that records call names + key arguments; the
// follow-up wiring adds the live-DB backend.
// ---------------------------------------------------------------------

// MembershipCall records a single repository invocation. The
// struct is the assertion surface for the live-DB slice's
// integration tests; the follow-up slice will populate
// RecordingMembershipRepository with the SQL-backed backend
// and assert on the recorded slice.
type MembershipCall struct {
	Method string
	UserID uuid.UUID
	// Other fields are method-specific; the type uses interface{}
	// payloads to avoid an explosion of typed structs for an
	// initial pass-through.
	TenantID uuid.UUID
	Role     Role
	Token    string
	// Email carries the folded email for LookupUserIDByEmail
	// calls (TKT-100). Empty for every other method.
	Email string
}

// RecordingMembershipRepository wraps an inner MembershipRepository
// and records every call. The inner is required (not nullable) so
// every recorded call is also exercised against a real impl — the
// in-memory one in this slice, the SQL-backed one in the
// follow-up.
type RecordingMembershipRepository struct {
	mu    sync.Mutex
	inner MembershipRepository
	calls []MembershipCall
}

// NewRecordingMembershipRepository wraps inner. inner must be
// non-nil; the wrapper panics on a nil inner so a misconfigured
// test fails fast at construction.
func NewRecordingMembershipRepository(inner MembershipRepository) *RecordingMembershipRepository {
	if inner == nil {
		panic("authz: NewRecordingMembershipRepository requires a non-nil inner")
	}
	return &RecordingMembershipRepository{inner: inner}
}

// Calls returns a snapshot of every recorded call. Tests assert
// on the order and arguments.
func (r *RecordingMembershipRepository) Calls() []MembershipCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]MembershipCall, len(r.calls))
	copy(out, r.calls)
	return out
}

func (r *RecordingMembershipRepository) record(c MembershipCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
}

// GetMemberships delegates and records.
func (r *RecordingMembershipRepository) GetMemberships(ctx context.Context, userID uuid.UUID) ([]TenantMembership, error) {
	r.record(MembershipCall{Method: "GetMemberships", UserID: userID})
	return r.inner.GetMemberships(ctx, userID)
}

// GetMembership delegates and records.
func (r *RecordingMembershipRepository) GetMembership(ctx context.Context, userID, tenantID uuid.UUID, role Role) (TenantMembership, error) {
	r.record(MembershipCall{Method: "GetMembership", UserID: userID, TenantID: tenantID, Role: role})
	return r.inner.GetMembership(ctx, userID, tenantID, role)
}

// AssignRole delegates and records.
func (r *RecordingMembershipRepository) AssignRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error {
	r.record(MembershipCall{Method: "AssignRole", UserID: userID, TenantID: tenantID, Role: role})
	return r.inner.AssignRole(ctx, userID, tenantID, role)
}

// RevokeRole delegates and records.
func (r *RecordingMembershipRepository) RevokeRole(ctx context.Context, userID, tenantID uuid.UUID, role Role) error {
	r.record(MembershipCall{Method: "RevokeRole", UserID: userID, TenantID: tenantID, Role: role})
	return r.inner.RevokeRole(ctx, userID, tenantID, role)
}

// IsB1Admin delegates and records.
func (r *RecordingMembershipRepository) IsB1Admin(ctx context.Context, userID uuid.UUID) (bool, error) {
	r.record(MembershipCall{Method: "IsB1Admin", UserID: userID})
	return r.inner.IsB1Admin(ctx, userID)
}

// CreateInvitation delegates and records.
func (r *RecordingMembershipRepository) CreateInvitation(ctx context.Context, inv Invitation) (Invitation, error) {
	r.record(MembershipCall{Method: "CreateInvitation", TenantID: inv.TenantID, Role: inv.Role})
	return r.inner.CreateInvitation(ctx, inv)
}

// AcceptInvitation delegates and records.
func (r *RecordingMembershipRepository) AcceptInvitation(ctx context.Context, token string, acceptingUserID uuid.UUID) (TenantMembership, error) {
	r.record(MembershipCall{Method: "AcceptInvitation", UserID: acceptingUserID, Token: token})
	return r.inner.AcceptInvitation(ctx, token, acceptingUserID)
}

// LookupUserIDByEmail delegates and records the folded email.
func (r *RecordingMembershipRepository) LookupUserIDByEmail(ctx context.Context, email string) (uuid.UUID, error) {
	r.record(MembershipCall{Method: "LookupUserIDByEmail", Email: NormalizeEmail(email)})
	return r.inner.LookupUserIDByEmail(ctx, email)
}

// LookupUserIDByBlindIndex delegates and records the tag. The
// inner must implement BlindIndexUserResolver (all production
// and in-memory impls do); otherwise fail closed loud — the
// switched read path must never silently fall back to plaintext.
func (r *RecordingMembershipRepository) LookupUserIDByBlindIndex(ctx context.Context, tag string) (uuid.UUID, error) {
	r.record(MembershipCall{Method: "LookupUserIDByBlindIndex", Token: tag})
	inner, ok := r.inner.(BlindIndexUserResolver)
	if !ok {
		return uuid.Nil, fmt.Errorf("%w: inner repository lacks blind-index lookup", ErrTenancyUnavailable)
	}
	return inner.LookupUserIDByBlindIndex(ctx, tag)
}

// ---------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------

// newInvitationToken returns a 32-byte cryptographically-random
// token, base64-URL-encoded for safe inclusion in URLs (the
// TKT-049 invite flow embeds the token in the email/SMS link).
func newInvitationToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf[:]), nil
}
