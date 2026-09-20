package authz

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Enrollment completion (TKT-102): every signup path atomically yields
// users row + membership/role + OPAQUE record, scoped to a
// server-resolved tenant (or a new `ind_` scope for Independents).
//
// Background: TKT-101 proved the orphan class — a self-enrolled customer
// carried a nil-tenant OPAQUE record plus zero users/membership rows, so
// every login denied at the tenant gate before any verifier check. The
// root cause was structural: OPAQUE enroll was the ONLY write, and no
// unit ever created the identity. This file is that unit: resolution
// precedes credential (the scope determines keys, roles, and gating),
// and the triple is written through idempotent steps so crash-retry
// resumes instead of forking.
//
// Audience table (session-agreed, enforced here):
//   - consumer     → `c.consumer` membership in the app-slug-resolved tid.
//   - independent  → new `ind_` scope + `c.independent` membership +
//     individual-subscription shape (per
//     docs/architecture/independent-provider-model.md).
//   - org_provider → invite token only (TKT-044/050 invite-only stands);
//     without a valid token the submission attaches nowhere.
//
// Boundary rules (structural, pinned by test):
//   - Roles never come from the client: EnrollmentRequest carries no
//     role field, and every role in the outcome is a server constant
//     (RoleConsumer / RoleIndependent) or the server-stored invite
//     row's role. A reflect test pins the absence of role/tenant
//     fields on the request struct.
//   - Slug outside / tid inside: the client sends an app slug; the
//     server resolves slug→tid; UUIDs never cross the boundary. The
//     outcome's TenantID is server-side only (audit/wiring), never a
//     client input.
//   - No enumeration: unknown slug, inactive slug, unknown/expired/
//     consumed/mismatched invite, existing-email conflicts, and
//     clobber attempts ALL collapse onto ErrEnrollmentDenied with a
//     single message — a probe learns nothing beyond "denied".
//
// Normalization (closes the TKT-100 enrollment residual): the unit
// stores NormalizeEmail(email) (TrimSpace+ToLower) as BOTH the users-row
// email AND the OPAQUE record sub, and ResolveRecord folds
// email-shaped ("@"-containing) subs identically at lookup — so
// enrollment and login keys agree case-insensitively and the
// mixed-case fork cannot occur for rows written through this unit.
//
// Transactionality (ticket Risk decision): the three rows all live in
// `public` on one Postgres, so a single DB transaction is available in
// production — but this hermetic unit does NOT assume one. Instead every
// step is idempotent (GetOrCreateUser on the folded email, AssignRole
// upsert, PutRecord upsert, ConsumeInvite idempotent per token+user),
// ordered user→membership→record, so a crash-retry resumes to the same
// triple instead of needing a compensating saga. The production
// tx-bundle is recorded follow-up wiring; the seam shapes here already
// fit inside one tx (all calls take ctx, no ambient state).
// Rejected: compensating saga (rejected: all three rows share one DB —
// a saga pays coordination cost for a failure mode a single tx plus
// idempotent retry already covers).
//
// Out of scope (explicitly NOT here): vertical policy engine, approval
// workflow, admin-console inbox (TKT-103 — this file exposes only the
// MembershipStatusHook seam); backfilling TKT-101's orphan rows
// (separate one-off re-enrollment, never auto-backfill); real
// SMTP/vendor email (no ownership proof — see residual below); the
// production tenants-anchor row for `ind_` scopes (recorded follow-up).
//
// Residual — no email-ownership proof: enrollment does not prove the
// presenter controls the email (no verification loop until TKT-099).
// The unit therefore guards ESTABLISHED triples (user+membership+record
// all present) against clobber/cross-attach, while a never-active email
// is first-claim. Invite-email binding constrains the provider paths;
// the consumer path stays self-serve per the audience table.

// Enrollment errors. Handlers map these onto the enrollment surface;
// the messages are deliberately generic — they carry no email, slug,
// token, tenant, or reason-site information, so every deny path is
// indistinguishable on the wire.
var (
	// ErrEnrollmentDenied is the single generic denial every deny
	// path collapses onto (unknown/inactive slug, missing/invalid
	// invite, email conflict, clobber attempt, cross-tenant attach).
	// A probe learns nothing beyond "denied" (no tenant or token
	// oracle).
	ErrEnrollmentDenied = errors.New("authz: enrollment denied")

	// ErrEnrollmentInvalid marks public-shape violations (malformed
	// email, empty/overlong record bytes, unknown audience, missing
	// consumer slug). The shape is public knowledge, so rejecting it
	// leaks nothing — mirroring ErrInvalidSub's contract.
	ErrEnrollmentInvalid = errors.New("authz: invalid enrollment request")

	// ErrEnrollmentUnavailable marks store outages (fail-closed).
	// An outage must never masquerade as a denial — mirroring
	// ErrRecordStoreUnavailable's contract.
	ErrEnrollmentUnavailable = errors.New("authz: enrollment unavailable")

	// ErrEnrollmentPendingApproval is the TKT-103 seam signal: the
	// MembershipStatusHook returned a non-active initial state and
	// the approval engine that would drive it is not wired yet.
	// Nothing is written when this fires. TKT-103 owns its wire
	// mapping and the pending-state storage/transitions.
	ErrEnrollmentPendingApproval = errors.New("authz: enrollment pending approval")
)

// MaxOpaqueRecordBytes mirrors the migration's
// opaque_records_record_len_chk (000005: octet_length(record) BETWEEN
// 1 AND 8192, spike-interim storage guard per ADR-017). Enrollment
// rejects empty/overlong envelopes fail-fast as ErrEnrollmentInvalid
// so the unit, the in-memory double, and the SQL CHECK agree without
// a round trip.
const MaxOpaqueRecordBytes = 8192

// MaxEnrollmentEmailLen mirrors journey.ValidateEmail's 254-char cap.
// The check lives here (rather than reusing journey's) because
// journey imports authz — sharing would be an import cycle. The two
// rules are intentionally identical in effect; if journey's changes,
// this comment's pointer (and the table test below) must be revisited.
const MaxEnrollmentEmailLen = 254

// EnrollmentAudience is the server-resolved signup class. The value
// arrives from server-side entry context (which app/form/route
// accepted the submission) — NEVER from a client field. Unknown
// values deny as ErrEnrollmentInvalid.
type EnrollmentAudience string

const (
	// AudienceConsumer is the self-serve consumer path: app slug →
	// tid, `c.consumer` membership.
	AudienceConsumer EnrollmentAudience = "consumer"
	// AudienceIndependent is the Independent-provider path:
	// self-serve only (unregulated); `c.independent` membership in a
	// new `ind_` scope. Invites are B2-admin-issued and always
	// tenant-attaching, so no invite kind exists for this path — a
	// token presented here is ignored (never consumed), exactly like
	// the consumer path.
	AudienceIndependent EnrollmentAudience = "independent"
	// AudienceOrgProvider is the org-managed provider path: invite
	// token only; no token attaches nowhere.
	AudienceOrgProvider EnrollmentAudience = "org_provider"
)

// IsValid reports whether a is a known audience.
func (a EnrollmentAudience) IsValid() bool {
	switch a {
	case AudienceConsumer, AudienceIndependent, AudienceOrgProvider:
		return true
	default:
		return false
	}
}

// InviteEntitlement is the server-side reading of a valid invite
// token. Invites are B2-admin-issued and ALWAYS tenant-attaching:
// every entitlement binds the enrollee into the inviting tenant
// with the invite row's role — there is no platform-issued
// entitlement kind (the superseded tenant-attach vs
// independent-creation generalization is collapsed; TKT-103 owns
// the kind column for tenant-attach invite validation). Every
// field is server-stored (invite row) — nothing here is
// caller-presented. Email is the bound address under the
// NormalizeEmail fold; enrollment denies on mismatch.
type InviteEntitlement struct {
	TenantID uuid.UUID // the inviting tenant; never Nil
	Role     Role      // server-stored invite role
	Email    string    // bound email, normalized
}

// IndependentScope is the minted `ind_` scope descriptor for an
// Independent enrollment (per independent-provider-model.md §§2–4):
// one schema per solo provider, disjoint `provider:`-namespaced scope
// id, same envelope shape as an org without a second key hierarchy.
type IndependentScope struct {
	// ProviderID is the server-minted opaque provider id (p_…).
	// Deterministic per user (see scopeForUser) so retries and
	// replays converge instead of minting parallel scopes.
	ProviderID string
	// ScopeID is the membership/record TenantID: a v5 UUID over the
	// disjoint namespace, so it can never collide with a random v4
	// tenant UUID (collision ≈ 2⁻¹²²) and needs no central allocator.
	ScopeID uuid.UUID
	// SchemaName is the `ind_<providerID>` schema the provider owns.
	SchemaName string
	// SubscriptionKind is the individual-subscription shape marker
	// ("individual") the billing/monetization layer drives. The
	// subscription provisioning itself is out of scope; this field
	// is the seam it reads.
	SubscriptionKind string
}

// IndependentSubscriptionIndividual is the only subscription kind
// enrollment emits (per monetization.md: independents take the
// individual tier, 0% session fee).
const IndependentSubscriptionIndividual = "individual"

// independentScopeNamespace is the v5 purpose string partitioning
// independent scope ids from every other UUID use. Changing it forks
// every existing scope — it is frozen by the same rule as claim
// names.
const independentScopeNamespace = "csprng-independent-scope:"

// scopeForUser derives the deterministic Independent scope for uid:
// provider id from the sha256 of the namespaced uid (12 base64url
// chars, opaque), scope id as v5 over the same namespace, schema
// ind_<providerID>. Determinism is load-bearing: a retry after a
// partial failure must re-derive the SAME scope, not mint a second
// one. Constraint (recorded): one user owns one independent scope;
// a human with two independent practices uses two logins (two
// emails) until multi-practice lands (future, not this slice).
func scopeForUser(uid uuid.UUID) IndependentScope {
	sum := sha256.Sum256([]byte(independentScopeNamespace + uid.String()))
	providerID := "p_" + base64.RawURLEncoding.EncodeToString(sum[:9])
	scopeID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(independentScopeNamespace+uid.String()))
	return IndependentScope{
		ProviderID:       providerID,
		ScopeID:          scopeID,
		SchemaName:       "ind_" + providerID,
		SubscriptionKind: IndependentSubscriptionIndividual,
	}
}

// MembershipInitialState is the TKT-103 approval seam: the policy
// engine's answer to "in what state does this membership start?".
// Today the only wired state is active; TKT-103 will return
// non-active states with pending/rejected storage + transitions.
type MembershipInitialState struct {
	Active bool
	Reason string // audit note, e.g. "active"
}

// MembershipStatusHook is the seam TKT-103 drives: industry defaults,
// tenant-admin overrides, and B1 presets resolve here. Enrollment
// consults it after channel resolution and before any write; a
// non-active answer fails closed with ErrEnrollmentPendingApproval
// (nothing written) until TKT-103 wires the pending states.
type MembershipStatusHook interface {
	InitialState(ctx context.Context, tenantID uuid.UUID, role Role) (MembershipInitialState, error)
}

// ActiveMembershipHook is the default hook: every membership starts
// active per current rules. Memberships are written active; pending
// states belong to TKT-103.
type ActiveMembershipHook struct{}

// InitialState always returns active. It never errors.
func (ActiveMembershipHook) InitialState(_ context.Context, _ uuid.UUID, _ Role) (MembershipInitialState, error) {
	return MembershipInitialState{Active: true, Reason: "active"}, nil
}

// MembershipStatusActive is the visibility value enrollment records
// on every written membership. TKT-103's discovery gating reads this
// vocabulary (bookable derives from approval, never self-asserted);
// no other value is produced by this slice.
const MembershipStatusActive = "active"

// ---------------------------------------------------------------------
// Store seams
// ---------------------------------------------------------------------

// UserDirectory is the enrollment-time user-row seam. It is deliberately
// SEPARATE from MembershipRepository: the repository is the read/grant
// contract the hot auth paths (mint/resolve) consume, and widening it
// with writes would couple every future repo impl (cached,
// read-replica) to provisioning. The directory owns creation only;
// tenancy reads stay on the repository. Production Bun adapters hit
// the same public.users table, so the two seams converge on one row.
type UserDirectory interface {
	// GetOrCreateUser returns the user row for the NORMALIZED email,
	// creating it when absent. created reports which happened.
	// Idempotent: concurrent/repeated calls for one folded email
	// converge on one row (UNIQUE on the normalized form + conflict
	// re-read in the Bun impl). Implementations MUST reject
	// non-normalized input (email != NormalizeEmail(email))
	// fail-closed — the fold must match enrollment or logins flap
	// per typed case (the TKT-100 rule).
	GetOrCreateUser(ctx context.Context, email string) (user User, created bool, err error)
}

// TenantDirectory is the entry-channel slug seam: app slug (client
// routing hint) → tid (server authority). Existence AND active status
// are checked together so unknown and inactive slugs deny
// indistinguishably — NO tenant-enumeration oracle. UUIDs never cross
// the boundary in either direction: input is a slug string, output a
// server-side UUID.
type TenantDirectory interface {
	// ResolveTenant maps slug to its active tenant id. Unknown slug,
	// inactive (non-'active') status, and lookup failures that mean
	// "no such servable tenant" ALL surface as ErrEnrollmentDenied
	// with one message. Genuine outages surface as a non-Denied
	// error (fail-closed, never "unknown tenant").
	ResolveTenant(ctx context.Context, slug string) (uuid.UUID, error)
}

// InviteDirectory is the invite-capability seam: token → entitlement.
// Invites are B2-admin-issued and always tenant-attaching — Consume
// is validate+mark in one atomic step (no lookup/consume TOCTOU): unknown, expired, consumed-by-other, and bound-email
// mismatch ALL collapse onto ErrEnrollmentDenied (no account/org
// enumeration — the TKT-050 safe-error rule). Consume is idempotent
// per (token, user): a retry by the same user replays the same
// entitlement (crash-retry resumes); any other user sees denied.
// The MEMBERSHIP write stays with the enrollment unit via
// Members.AssignRole (one writer, idempotent) — Consume only burns
// the capability.
type InviteDirectory interface {
	ConsumeInvite(ctx context.Context, token, email string, userID uuid.UUID, now time.Time) (InviteEntitlement, error)
}

// EnrollmentIdempotency is the double-submit guard seam: keyed replay
// of enrollment outcomes. Only SUCCESSES are stored — denials always
// recompute (state may have changed: a fresh token, a newly active
// tenant). Saves are best-effort (a lost save only loses replay, it
// never blocks enrollment — mirroring journey.storeOutcome).
type EnrollmentIdempotency interface {
	Load(ctx context.Context, op, key string) (*EnrollmentOutcome, error)
	Save(ctx context.Context, op, key string, out *EnrollmentOutcome) error
}

// ---------------------------------------------------------------------
// In-memory fakes (hermetic tests; production Bun adapters live in
// enrollment_bun.go — invites production wiring lands with TKT-103's
// token generalization, which owns the kind column)
// ---------------------------------------------------------------------

// InMemoryUserDirectory is the hermetic UserDirectory: folded-email →
// row, deterministic ids via NewID (default uuid.New), fakeable clock
// via Now (default time.Now UTC). Extra assertion helpers (Find,
// Count) live on the struct, NOT the interface, so production impls
// stay narrow.
type InMemoryUserDirectory struct {
	mu    sync.Mutex
	users map[string]User // NormalizeEmail(email) → row
	Now   func() time.Time
	NewID func() uuid.UUID
}

// NewInMemoryUserDirectory returns an empty directory.
func NewInMemoryUserDirectory() *InMemoryUserDirectory {
	return &InMemoryUserDirectory{users: make(map[string]User)}
}

func (d *InMemoryUserDirectory) clock() time.Time {
	if d != nil && d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

func (d *InMemoryUserDirectory) mintID() uuid.UUID {
	if d != nil && d.NewID != nil {
		return d.NewID()
	}
	return uuid.New()
}

// GetOrCreateUser implements UserDirectory. Non-normalized input is
// rejected (contract enforcement); a folded email claimed twice
// returns the first row (first-claim wins — the pre-verification
// residual recorded in the file header).
func (d *InMemoryUserDirectory) GetOrCreateUser(_ context.Context, email string) (User, bool, error) {
	if d == nil {
		return User{}, false, fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if email == "" || email != NormalizeEmail(email) {
		return User{}, false, fmt.Errorf("%w: email must be normalized", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if u, ok := d.users[email]; ok {
		return u, false, nil
	}
	now := d.clock()
	u := User{ID: d.mintID(), Email: email, CreatedAt: now, UpdatedAt: now}
	if d.users == nil {
		d.users = make(map[string]User)
	}
	d.users[email] = u
	return u, true, nil
}

// Find returns the row for the folded email (test assertion helper;
// NOT part of UserDirectory).
func (d *InMemoryUserDirectory) Find(email string) (User, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	u, ok := d.users[NormalizeEmail(email)]
	return u, ok
}

// SetEmailLookup implements UserLookupWriter: stores the TKT-127
// Transit HMAC tag on the row for userID. Idempotent (same tag
// rewrites cleanly). Unknown IDs and empty tags fail closed —
// the enrollment unit maps them onto Unavailable so a lost tag
// fill retries instead of denying the user.
func (d *InMemoryUserDirectory) SetEmailLookup(_ context.Context, userID uuid.UUID, tag string) error {
	if d == nil {
		return fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if userID == uuid.Nil || tag == "" {
		return fmt.Errorf("%w: SetEmailLookup requires a user id and a non-empty tag", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for email, u := range d.users {
		if u.ID == userID {
			u.EmailLookup = tag
			d.users[email] = u
			return nil
		}
	}
	return fmt.Errorf("%w: unknown user for email_lookup fill", ErrEnrollmentUnavailable)
}

// SetEncryptedEmail implements EncryptedEmailWriter: stores the L3
// AES-GCM ciphertext on the row for userID. Fail-closed: empty
// ciphertext is never written (encrypt failure must abort, not
// leave an empty column).
func (d *InMemoryUserDirectory) SetEncryptedEmail(_ context.Context, userID uuid.UUID, ciphertext string) error {
	if d == nil {
		return fmt.Errorf("%w: no user directory", ErrEnrollmentUnavailable)
	}
	if userID == uuid.Nil || ciphertext == "" {
		return fmt.Errorf("%w: SetEncryptedEmail requires a user id and non-empty ciphertext", ErrEnrollmentInvalid)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for email, u := range d.users {
		if u.ID == userID {
			u.EncryptedEmail = ciphertext
			d.users[email] = u
			return nil
		}
	}
	return fmt.Errorf("%w: unknown user for encrypted_email fill", ErrEnrollmentUnavailable)
}

// Compile-time conformance: the in-memory directory persists the
// TKT-128 dual-write ciphertext (EncryptedEmailWriter seam).
var _ EncryptedEmailWriter = (*InMemoryUserDirectory)(nil)

// Compile-time conformance: the in-memory directory persists the
// TKT-127 dual-write tag (UserLookupWriter seam, see pii.go).
var _ UserLookupWriter = (*InMemoryUserDirectory)(nil)

// Count reports the row count (test assertion helper).
func (d *InMemoryUserDirectory) Count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.users)
}

// InMemoryTenantDirectory is the hermetic TenantDirectory: slug →
// {id, active}. Resolve denies unknown and inactive identically.
type InMemoryTenantDirectory struct {
	mu      sync.Mutex
	ids     map[string]uuid.UUID
	active  map[string]bool
	failAll error // when non-nil, every call fails closed with it
}

// NewInMemoryTenantDirectory returns an empty directory.
func NewInMemoryTenantDirectory() *InMemoryTenantDirectory {
	return &InMemoryTenantDirectory{ids: make(map[string]uuid.UUID), active: make(map[string]bool)}
}

// SeedTenant registers slug → id with its active flag (active means
// servable: status 'active' in production terms).
func (d *InMemoryTenantDirectory) SeedTenant(slug string, id uuid.UUID, active bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids == nil {
		d.ids = make(map[string]uuid.UUID)
		d.active = make(map[string]bool)
	}
	d.ids[slug] = id
	d.active[slug] = active
}

// FailAll arms a fail-closed outage (test helper).
func (d *InMemoryTenantDirectory) FailAll(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failAll = err
}

// ResolveTenant implements TenantDirectory. Unknown and inactive
// collapse onto the single generic denial.
func (d *InMemoryTenantDirectory) ResolveTenant(_ context.Context, slug string) (uuid.UUID, error) {
	if d == nil {
		return uuid.Nil, fmt.Errorf("%w: no tenant directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.failAll != nil {
		return uuid.Nil, d.failAll
	}
	id, ok := d.ids[slug]
	if !ok || !d.active[slug] {
		return uuid.Nil, ErrEnrollmentDenied
	}
	return id, nil
}

// InMemoryInviteDirectory is the hermetic InviteDirectory: token →
// {entitlement, expiresAt, consumedBy}. Times compare against the
// caller-passed now (fakeable, no clock field needed).
type InMemoryInviteDirectory struct {
	mu         sync.Mutex
	entitle    map[string]InviteEntitlement
	expires    map[string]time.Time
	consumedBy map[string]*uuid.UUID
}

// NewInMemoryInviteDirectory returns an empty directory.
func NewInMemoryInviteDirectory() *InMemoryInviteDirectory {
	return &InMemoryInviteDirectory{
		entitle:    make(map[string]InviteEntitlement),
		expires:    make(map[string]time.Time),
		consumedBy: make(map[string]*uuid.UUID),
	}
}

// SeedInvite registers a token with its entitlement and expiry. The
// bound email is normalized at seed so the store speaks the same
// fold as enrollment (contract: impls store/compare normalized).
func (d *InMemoryInviteDirectory) SeedInvite(token string, ent InviteEntitlement, expiresAt time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.entitle == nil {
		d.entitle = make(map[string]InviteEntitlement)
		d.expires = make(map[string]time.Time)
		d.consumedBy = make(map[string]*uuid.UUID)
	}
	ent.Email = NormalizeEmail(ent.Email)
	d.entitle[token] = ent
	d.expires[token] = expiresAt
}

// ConsumeInvite implements InviteDirectory: unknown, expired,
// consumed-by-other, and bound-email mismatch all deny identically.
// Consumed-by-me replays the entitlement (idempotent retry).
func (d *InMemoryInviteDirectory) ConsumeInvite(_ context.Context, token, email string, userID uuid.UUID, now time.Time) (InviteEntitlement, error) {
	if d == nil {
		return InviteEntitlement{}, fmt.Errorf("%w: no invite directory", ErrEnrollmentUnavailable)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ent, ok := d.entitle[token]
	if !ok {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	if !now.Before(d.expires[token]) {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	if by := d.consumedBy[token]; by != nil {
		if *by != userID {
			return InviteEntitlement{}, ErrEnrollmentDenied
		}
		return ent, nil
	}
	if ent.Email != NormalizeEmail(email) {
		return InviteEntitlement{}, ErrEnrollmentDenied
	}
	uid := userID
	d.consumedBy[token] = &uid
	return ent, nil
}

// ConsumedBy reports which user consumed the token, if any (test
// helper; NOT part of InviteDirectory).
func (d *InMemoryInviteDirectory) ConsumedBy(token string) (*uuid.UUID, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	by, ok := d.consumedBy[token]
	if !ok || by == nil {
		return nil, false
	}
	uid := *by
	return &uid, true
}

// InMemoryEnrollmentIdempotency is the hermetic double-submit guard:
// (op, key) → outcome copy. Load-miss returns (nil, nil) like the
// journey replay (miss means first-time, never an error to the
// caller); Save is first-write-wins.
type InMemoryEnrollmentIdempotency struct {
	mu      sync.Mutex
	records map[string]*EnrollmentOutcome
}

// NewInMemoryEnrollmentIdempotency returns an empty guard.
func NewInMemoryEnrollmentIdempotency() *InMemoryEnrollmentIdempotency {
	return &InMemoryEnrollmentIdempotency{records: make(map[string]*EnrollmentOutcome)}
}

// Load implements EnrollmentIdempotency.
func (d *InMemoryEnrollmentIdempotency) Load(_ context.Context, op, key string) (*EnrollmentOutcome, error) {
	if d == nil {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if out, ok := d.records[op+"\x00"+key]; ok {
		return out.copy(), nil
	}
	return nil, nil
}

// Save implements EnrollmentIdempotency (first-write-wins).
func (d *InMemoryEnrollmentIdempotency) Save(_ context.Context, op, key string, out *EnrollmentOutcome) error {
	if d == nil || out == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := op + "\x00" + key
	if _, ok := d.records[k]; ok {
		return nil
	}
	if d.records == nil {
		d.records = make(map[string]*EnrollmentOutcome)
	}
	d.records[k] = out.copy()
	return nil
}

// ---------------------------------------------------------------------
// Request / outcome / deps
// ---------------------------------------------------------------------

// EnrollmentRequest is the enrollment input. NOTE the absent fields:
// no role, no tenant id — roles resolve server-side (constants or the
// invite row) and tenants resolve from the slug. A reflect test pins
// this absence so a future field cannot smuggle client authority in.
type EnrollmentRequest struct {
	// Email is the raw human-presented address; the unit normalizes
	// it (NormalizeEmail) and stores/keys the normalized form on
	// both sides.
	Email string
	// Audience is the SERVER-RESOLVED signup class (which entry
	// accepted the submission), never a client field value.
	Audience EnrollmentAudience
	// AppSlug is the client routing hint (slug outside); the server
	// resolves it to a tid (tid inside). Consumer path only.
	AppSlug string
	// InviteToken is the bearer capability. Provider paths consume
	// it; the consumer path ignores it (never burns a capability on
	// the wrong path — the token stays valid for its real use).
	InviteToken string
	// Record is the OPAQUE envelope bytes (opaque to Core: stored +
	// served, never interpreted).
	Record []byte
	// IdempotencyKey is the optional client double-submit guard.
	IdempotencyKey string
}

// EnrollmentOutcome is the completed (or replayed) enrollment.
// TenantID/Scope are server-side wiring/audit values — the client
// receives only what the handler layer projects (never the UUID,
// per slug-outside/tid-inside).
type EnrollmentOutcome struct {
	UserID           uuid.UUID
	Email            string // normalized
	TenantID         uuid.UUID
	Role             Role
	MembershipStatus string // MembershipStatusActive (visibility hook TKT-103 reads)
	Independent      *IndependentScope
	Created          bool // false on idempotent replay/resume
}

// copy deep-copies the outcome (record-adjacent hygiene: callers can
// never retain the stored guard copy).
func (o *EnrollmentOutcome) copy() *EnrollmentOutcome {
	if o == nil {
		return nil
	}
	out := *o
	if o.Independent != nil {
		sc := *o.Independent
		out.Independent = &sc
	}
	return &out
}

// EnrollmentDeps wires the unit. Nil stores fail closed
// (ErrEnrollmentUnavailable — a missing seam must never read as a
// denial). Nil StatusHook selects ActiveMembershipHook. Nil Now
// selects time.Now UTC (tests pin it). Nil Idempotency disables
// keyed replay (natural replay still applies). Nil BlindIndex
// disables the TKT-127 dual-write (legacy plaintext-only rows —
// the pre-phase-3 behavior, byte-identical); non-nil enables it
// (tags computed via Transit BEFORE any write, fail-closed on
// HMAC error — never a row without its tag).
type EnrollmentDeps struct {
	Users       UserDirectory
	Members     MembershipRepository
	Records     OpaqueRecordStore
	Tenants     TenantDirectory
	Invites     InviteDirectory
	StatusHook  MembershipStatusHook
	Idempotency EnrollmentIdempotency
	Now         func() time.Time
	BlindIndex        BlindIndexer
	EncryptedWriter EncryptedEmailWriter // TKT-128: L3 AES-GCM ciphertext dual-write
	Encryptor      EmailEncryptor      // TKT-128: L3 AES-GCM encryption (SMTP-boundary-only)
}

func (d EnrollmentDeps) clock() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

func (d EnrollmentDeps) hook() MembershipStatusHook {
	if d.StatusHook != nil {
		return d.StatusHook
	}
	return ActiveMembershipHook{}
}

// validateEnrollmentEmail is the local email shape check. Local (not
// journey.ValidateEmail) because journey imports authz — sharing
// would cycle. Same effect by construction: trimmed input (the unit
// normalizes first), non-empty, ≤254 chars, no spaces, one @ with a
// dot past it. Deliverability is the mailer's job (TKT-099), not the
// unit's.
func validateEnrollmentEmail(email string) error {
	if email == "" || len(email) > MaxEnrollmentEmailLen || strings.Contains(email, " ") {
		return ErrEnrollmentInvalid
	}
	at := strings.Index(email, "@")
	if at < 1 || at == len(email)-1 || !strings.Contains(email[at+1:], ".") {
		return ErrEnrollmentInvalid
	}
	return nil
}

// validateEnrollmentSlug checks the consumer slug is a plausible
// routing hint before resolution. It deliberately does NOT enforce
// journey's frozen regex (owned by TKT-049 — forking it risks drift);
// the directory + DB CHECK own the canonical shape. Malformed here
// means "never a tenant" (empty/overlong/whitespace/uppercase), so
// ErrEnrollmentInvalid leaks nothing.
func validateEnrollmentSlug(slug string) error {
	if slug == "" || len(slug) > 64 {
		return ErrEnrollmentInvalid
	}
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		case r == '-':
		default:
			return ErrEnrollmentInvalid
		}
	}
	return nil
}

// ---------------------------------------------------------------------
// Enroll — the unit
// ---------------------------------------------------------------------

// enrollmentIdemOp is the idempotency namespace for keyed replays.
const enrollmentIdemOp = "enrollment"

// Enroll completes one enrollment: resolve entry channel → consult
// the approval seam → write users row + membership + OPAQUE record.
//
// Step order is load-bearing:
//  1. Validate shape (audience, email, record bytes) — public-shape
//     rejections (ErrEnrollmentInvalid) before any store touch.
//  2. Keyed replay: a stored success for the idempotency key
//     re-serves the identical outcome (double-submit safe).
//  3. Resolve the entry channel (slug→tid existence+active; invite
//     token→entitlement). Denials here write nothing on the consumer
//     path (slug resolves before user creation); the org and
//     independent paths create the inert user row first (the consume
//     needs a uid; the independent scope derives from it) — inert
//     rows carry no membership/record and deny at login.
//  4. Approval seam: non-active initial states fail closed with
//     ErrEnrollmentPendingApproval (nothing further written).
//  5. User row (idempotent GetOrCreateUser on the folded email).
//  6. Membership reconciliation (idempotent AssignRole; replay and
//     resume rules below).
//  7. OPAQUE record (upsert keyed by the normalized email, bound to
//     the resolved tid — NEVER nil-tenant: the TKT-101 closure).
//
// Replay/resume rules for a pre-existing email (no clobber, no
// cross-attach, resumable partials):
//   - Active membership (tid, role) present: replay iff the stored
//     record bytes equal the presented ones (constant-time compare);
//     differ → ErrEnrollmentDenied (clobber attempt); absent →
//     PutRecord resumes the partial.
//   - No active membership anywhere (inert row from a denied/partial
//     attempt): proceed as fresh (heals inert rows; legitimate
//     token-retry path).
//   - Active memberships elsewhere (established identity): deny —
//     new attachments arrive via invite-accept flows, never by
//     re-enrolling the email into another scope.
//
// Known residual (reasoned, not fixable here): a revoked-then-
// re-enrolling email reads as inert (GetMembership collapses
// revoked→not-found by TKT-052's anti-oracle design), so self-service
// re-enrollment can re-activate a revoked membership via AssignRole's
// re-grant rule. Distinguishing revoked from absent through the
// current MembershipRepository contract would punch a hole in the
// no-enumeration collapse — so the distinction must arrive via
// TKT-103's status model, not here. The clobber guard still holds:
// only the same email's own credential resumes.
func Enroll(ctx context.Context, deps EnrollmentDeps, req EnrollmentRequest) (*EnrollmentOutcome, error) {
	now := deps.clock()

	if !req.Audience.IsValid() {
		return nil, ErrEnrollmentInvalid
	}
	email := NormalizeEmail(req.Email)
	if err := validateEnrollmentEmail(email); err != nil {
		return nil, err
	}
	if len(req.Record) == 0 || len(req.Record) > MaxOpaqueRecordBytes {
		return nil, ErrEnrollmentInvalid
	}
	if deps.Users == nil || deps.Members == nil || deps.Records == nil {
		return nil, fmt.Errorf("%w: missing enrollment stores", ErrEnrollmentUnavailable)
	}

	if req.IdempotencyKey != "" && deps.Idempotency != nil {
		if hit, err := deps.Idempotency.Load(ctx, enrollmentIdemOp, req.IdempotencyKey); err == nil && hit != nil {
			out := hit.copy()
			out.Created = false
			return out, nil
		}
		// Load errors (or miss) mean first-time: never propagate a
		// guard failure as a denial (mirrors journey.replay).
	}

	// ---- TKT-127 dual-write pre-computation. ----
	// When a BlindIndexer is wired, the HMAC tag is computed FIRST
	// — before ANY store write — so a Transit failure aborts with
	// ErrEnrollmentUnavailable while the triple is still untouched
	// (never a row without its tag: the fail-closed rule). The tag
	// is threaded into the user fill (step 5b) and the record
	// write (step 7) below. Plaintext stays the source of truth:
	// every read below still keys on the normalized email, and a
	// nil BlindIndex skips tagging entirely (legacy rows,
	// byte-identical). The input is the already-normalized email —
	// the same NormalizeEmail fold the backfill CLI uses — so
	// enrollment tags, backfill tags, and login tags agree.
	var blindTag string
	if deps.BlindIndex != nil {
		tag, err := deps.BlindIndex.BlindIndexEmailLookup(ctx, email)
		if err != nil {
			return nil, fmt.Errorf("%w: blind index hmac: %v", ErrEnrollmentUnavailable, err)
		}
		if tag == "" {
			return nil, fmt.Errorf("%w: blind index returned empty tag", ErrEnrollmentUnavailable)
		}
		blindTag = tag
	}

	// ---- 3. Resolve the entry channel. ----
	var (
		tid  uuid.UUID
		role Role
		ind  *IndependentScope
		uid  uuid.UUID
		user *User
	)
	needUserFirst := false
	switch req.Audience {
	case AudienceConsumer:
		slug := strings.TrimSpace(req.AppSlug)
		if err := validateEnrollmentSlug(slug); err != nil {
			return nil, err
		}
		if deps.Tenants == nil {
			return nil, fmt.Errorf("%w: missing tenant directory", ErrEnrollmentUnavailable)
		}
		resolved, err := deps.Tenants.ResolveTenant(ctx, slug)
		if err != nil {
			if errors.Is(err, ErrEnrollmentDenied) {
				return nil, ErrEnrollmentDenied
			}
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
		tid, role = resolved, RoleConsumer
		// A token on the consumer path is IGNORED, never consumed:
		// burning a capability on the wrong path would destroy its
		// real use. The token stays valid for the provider path.
	case AudienceOrgProvider:
		// TKT-050 09-12 rule: no token → queue/reject, never attach.
		// The denial is generic (identical to bad-token) and writes
		// nothing.
		if strings.TrimSpace(req.InviteToken) == "" {
			return nil, ErrEnrollmentDenied
		}
		needUserFirst = true
	case AudienceIndependent:
		// Self-serve only: a token presented on this path is
		// IGNORED, never consumed (same wrong-path rule as the
		// consumer path — the capability stays valid for its real
		// tenant-attach use). The user row is still needed first:
		// the deterministic per-user scope derives from the uid,
		// so it must exist before scope derivation below.
		needUserFirst = true
	}
	// Provider paths need the uid before consuming the token (org)
	// or deriving the deterministic scope (independent).
	if needUserFirst {
		u, _, err := deps.Users.GetOrCreateUser(ctx, email)
		if err != nil {
			return nil, mapEnrollmentStoreError(err)
		}
		uid, user = u.ID, &u
	}

	switch req.Audience {
	case AudienceOrgProvider:
		if deps.Invites == nil {
			return nil, fmt.Errorf("%w: missing invite directory", ErrEnrollmentUnavailable)
		}
		ent, err := deps.Invites.ConsumeInvite(ctx, req.InviteToken, email, uid, now)
		if err != nil {
			if errors.Is(err, ErrEnrollmentDenied) {
				return nil, ErrEnrollmentDenied
			}
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
		if ent.TenantID == uuid.Nil {
			return nil, ErrEnrollmentDenied
		}
		if !ent.Role.IsValid() || ent.Role.IsB1Platform() {
			// Defense in depth: invite rows must never mint B1 or
			// unknown roles through enrollment (issuance allowlists
			// exclude them; the unit re-checks at the attach point).
			return nil, ErrEnrollmentDenied
		}
		tid, role = ent.TenantID, ent.Role
	case AudienceIndependent:
		// Self-serve only: the deterministic per-user scope below.
		// Regulated vs unregulated is vertical policy (TKT-103) —
		// enrollment lands every Independent in the same `ind_`
		// scope discipline.
		sc := scopeForUser(uid)
		ind = &sc
		tid, role = sc.ScopeID, RoleIndependent
	}

	// ---- 4. Approval seam (TKT-103 hook; active-only today). ----
	st, err := deps.hook().InitialState(ctx, tid, role)
	if err != nil {
		return nil, fmt.Errorf("%w: status hook: %v", ErrEnrollmentUnavailable, err)
	}
	if !st.Active {
		return nil, ErrEnrollmentPendingApproval
	}

	// ---- 5. User row (consumer path creates here — after channel
	// resolution, so unknown-slug denials write nothing). ----
	created := false
	if user == nil {
		u, wasCreated, err := deps.Users.GetOrCreateUser(ctx, email)
		if err != nil {
			return nil, mapEnrollmentStoreError(err)
		}
		uid, user, created = u.ID, &u, wasCreated
	}

	// ---- 5b. TKT-127 dual-write tag fill. ----
	// Single convergence point for both creation branches above:
	// the users row exists here (fresh or resumed), so the tag
	// fill is idempotent — a crash between creation and fill
	// heals on retry (existing row → fill), or via the
	// idempotent backfill CLI. A missing UserLookupWriter
	// capability or a fill error fails closed Unavailable (loud):
	// dual-write is all-or-nothing per enrollment, never a
	// silent plaintext-only row while the flag is on.
	if blindTag != "" {
		writer, ok := deps.Users.(UserLookupWriter)
		if !ok {
			return nil, fmt.Errorf("%w: user directory lacks email_lookup fill", ErrEnrollmentUnavailable)
		}
		if err := writer.SetEmailLookup(ctx, uid, blindTag); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
	}

	// ---- 5c. TKT-128 dual-write ciphertext fill. ----
	// Fail-closed: encrypt failure aborts the enrollment (never a
	// row with empty ciphertext); DB write failure logs the error
	// but still aborts so the caller knows the write did not converge.
	// The encryptor is separate from the blind-index service (L3 key
	// `pii-email`, separate rotation/audit); a nil encryptor selects
	// legacy plaintext-only behavior byte-for-byte.
	if deps.Encryptor != nil {
		ciphertext, err := deps.Encryptor.EncryptEmail(ctx, email)
		if err != nil {
			return nil, fmt.Errorf("%w: encrypted_email encrypt: %v", ErrEnrollmentUnavailable, err)
		}
		if ciphertext == "" {
			return nil, fmt.Errorf("%w: encrypted_email empty ciphertext", ErrEnrollmentUnavailable)
		}
		if writer, ok := deps.Users.(EncryptedEmailWriter); ok {
			if err := writer.SetEncryptedEmail(ctx, uid, ciphertext); err != nil {
				return nil, fmt.Errorf("%w: encrypted_email write: %v", ErrEnrollmentUnavailable, err)
			}
		} else if deps.EncryptedWriter != nil {
			if err := deps.EncryptedWriter.SetEncryptedEmail(ctx, uid, ciphertext); err != nil {
				return nil, fmt.Errorf("%w: encrypted_email write: %v", ErrEnrollmentUnavailable, err)
			}
		} else {
			return nil, fmt.Errorf("%w: user directory lacks encrypted_email fill", ErrEnrollmentUnavailable)
		}
	}

	// ---- 6. Membership reconciliation. ----
	if _, err := deps.Members.GetMembership(ctx, uid, tid, role); err != nil {
		if !errors.Is(err, ErrMembershipNotFound) {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
		// No active (tid, role) row: fresh attach or inert heal —
		// but never a new attachment for an established identity.
		ms, err := deps.Members.GetMemberships(ctx, uid)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
		established := false
		for _, m := range ms {
			if m.IsActive() {
				established = true
				break
			}
		}
		if established {
			return nil, ErrEnrollmentDenied
		}
		if err := deps.Members.AssignRole(ctx, uid, tid, role); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
	}
	// else: active row present — replay/resume; the record step decides.

	// ---- 7. OPAQUE record, keyed by the HMAC blind index (TKT-127
	// architecture: opaque_records.sub holds the blinded index, not
	// plaintext email) and bound to the resolved tid — never nil-tenant
	// (the TKT-101 closure: every servable record carries the scope
	// login will gate on). ----
	sub := email
	if blindTag != "" {
		sub = blindTag
	}
	existing, err := deps.Records.GetRecord(ctx, sub)
	switch {
	case err == nil:
		if subtle.ConstantTimeCompare(existing.Record, req.Record) != 1 {
			// Established triple, different bytes: clobber attempt
			// (or a forked envelope) — deny, keep the original.
			return nil, ErrEnrollmentDenied
		}
	case errors.Is(err, ErrRecordNotFound):
		rec := OpaqueRecord{Sub: sub, TenantID: &tid, Record: append([]byte(nil), req.Record...)}
		if blindTag != "" {
			// TKT-127 dual-write: bind the login-time resolution
			// FK at write time. The uid is already in hand —
			// no extra lookup, no extra failure mode beyond the
			// record write itself.
			uidCopy := uid
			rec.UserID = &uidCopy
		}
		if err := deps.Records.PutRecord(ctx, rec); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
		}
	default:
		return nil, fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
	}

	out := &EnrollmentOutcome{
		UserID:           uid,
		Email:            email,
		TenantID:         tid,
		Role:             role,
		MembershipStatus: MembershipStatusActive,
		Independent:      ind,
		Created:          created,
	}
	if req.IdempotencyKey != "" && deps.Idempotency != nil {
		_ = deps.Idempotency.Save(ctx, enrollmentIdemOp, req.IdempotencyKey, out)
	}
	return out, nil
}

// mapEnrollmentStoreError maps UserDirectory failures onto the unit's
// vocabulary: contract violations (non-normalized input — a caller
// bug, since Enroll always normalizes) surface as Invalid; everything
// else is an outage (fail-closed, never a denial).
func mapEnrollmentStoreError(err error) error {
	if errors.Is(err, ErrEnrollmentInvalid) {
		return err
	}
	if errors.Is(err, ErrEnrollmentDenied) {
		return ErrEnrollmentDenied
	}
	return fmt.Errorf("%w: %v", ErrEnrollmentUnavailable, err)
}
